import { listen } from "@tauri-apps/api/event";
import { useSyncExternalStore } from "react";
import { agent } from "./rpc";
import type { SimilarPair, WorldAction, WorldEditDonePayload, WorldEditStart } from "./types";

/** Runs of Story World's AI button. They are kept here rather than in the
 *  panel: opening a sheet or another panel unmounts it, and a run the writer
 *  paid for must still be there when they come back. */
export interface WorldRun {
  action: WorldAction;
  phase: "running" | "stopping" | "over";
  runId?: string;
  outcome?: WorldEditDonePayload["outcome"];
  reason?: string;
  /** Why there was nothing to run. */
  nothing?: WorldEditStart["nothing"];
  /** The run could not be started or stopped. */
  error?: unknown;
  itemIds: string[];
  note: string;
  similar: SimilarPair[];
  omitted: number;
}

/** Where a run belongs: an element's sheet, or without entityId the list. */
export interface WorldScope {
  projectId: string;
  entityId?: string;
}

interface Slot {
  run?: WorldRun;
  /** Field changes applied from the sheet, still to be put back. */
  applied: string[];
}

const EMPTY: Slot = { applied: [] };
/** After this long without word of a stopped run, it is taken to be over: the
 *  engine may have restarted and forgotten it. */
const STOP_GRACE_MS = 10_000;

const slots = new Map<string, Slot>();
const watchers = new Set<() => void>();
const keyOf = (s: WorldScope) => `${s.projectId}/${s.entityId ?? ""}`;

function update(key: string, patch: Partial<Slot>) {
  slots.set(key, { ...(slots.get(key) ?? EMPTY), ...patch });
  watchers.forEach((w) => w());
}

let listening: Promise<unknown> | null = null;
function listenOnce() {
  listening ??= listen<WorldEditDonePayload>("agent-world", ({ payload }) => {
    const key = keyOf({ projectId: payload.project_id, entityId: payload.entity_id });
    const run = slots.get(key)?.run;
    // The end can arrive before the reply that names the run.
    if (!run || run.phase === "over" || (run.runId && run.runId !== payload.run_id)) return;
    update(key, {
      run: {
        ...run, phase: "over", runId: payload.run_id, outcome: payload.outcome, reason: payload.reason,
        itemIds: payload.item_ids ?? [], note: payload.note ?? "", similar: payload.similar ?? [], omitted: payload.omitted ?? 0,
      },
    });
  }).catch((e) => { listening = null; throw e; });
  return listening;
}

export async function startWorldRun(scope: WorldScope, action: WorldAction, instruction?: string): Promise<void> {
  const key = keyOf(scope);
  const current = slots.get(key)?.run;
  if (current && current.phase !== "over") return;
  const run: WorldRun = { action, phase: "running", itemIds: [], note: "", similar: [], omitted: 0 };
  update(key, { run, applied: [] });
  try {
    await listenOnce();
    const res = await agent.worldEdit(scope.projectId, scope.entityId, action, instruction);
    const now = slots.get(key)?.run;
    if (!now || now.phase === "over") return;
    if (!res.started) update(key, { run: { ...now, phase: "over", nothing: res.nothing } });
    else {
      update(key, { run: { ...now, runId: res.run_id } });
      // Stop was pressed before the run had a name.
      if (now.phase === "stopping") await stop(key, res.run_id!);
    }
  } catch (error) {
    update(key, { run: { ...run, phase: "over", error } });
  }
}

async function stop(key: string, runId: string) {
  await agent.cancel(runId);
  setTimeout(() => {
    const run = slots.get(key)?.run;
    if (run?.runId === runId && run.phase === "stopping") update(key, { run: { ...run, phase: "over", outcome: "cancelled" } });
  }, STOP_GRACE_MS);
}

export async function stopWorldRun(scope: WorldScope): Promise<void> {
  const key = keyOf(scope);
  const run = slots.get(key)?.run;
  if (!run || run.phase !== "running") return;
  update(key, { run: { ...run, phase: "stopping" } });
  if (!run.runId) return;
  try {
    await stop(key, run.runId);
  } catch (error) {
    const now = slots.get(key)?.run;
    if (now?.phase === "stopping") update(key, { run: { ...now, phase: "over", error } });
  }
}

/** Takes what a finished run said off the screen. */
export function clearWorldRun(scope: WorldScope) {
  const slot = slots.get(keyOf(scope));
  if (slot?.run?.phase === "over") update(keyOf(scope), { run: undefined });
}

export const setAppliedChanges = (scope: WorldScope, applied: string[]) => update(keyOf(scope), { applied });

export function useWorldAi(scope: WorldScope): Slot {
  const key = keyOf(scope);
  return useSyncExternalStore(
    (watch) => { watchers.add(watch); return () => watchers.delete(watch); },
    () => slots.get(key) ?? EMPTY,
  );
}

/** For tests: the store outlives a component on purpose. */
export function resetWorldAi() {
  slots.clear();
  listening = null;
}
