import { useCallback, useEffect, useState } from "react";
import { X } from "lucide-react";
import { useEngineEvent } from "../hooks/useEngineEvent";
import { fieldLabel, fieldSlot, isFieldChange, proposedValue, type FieldChange } from "../lib/fieldChange";
import { useI18n, type MessageKey } from "../lib/i18n";
import { proposals } from "../lib/rpc";
import { reasonMessage, rpcErrorMessage } from "../lib/rpcMessage";
import type { SuggestionEvidence, WorldAction } from "../lib/types";
import { clearWorldRun, setAppliedChanges, startWorldRun, stopWorldRun, useWorldAi, type WorldRun, type WorldScope } from "../lib/worldAi";
import "./WorldAi.css";

/** Why the AI button cannot be used here, null when it can. */
export type WorldAiBlock = "trial" | "off" | null;

interface ButtonProps {
  label: string;
  open: boolean;
  blocked: WorldAiBlock;
  onToggle: () => void;
}

/** aria-disabled rather than disabled: pressing it says why, which a tooltip
 *  cannot do on a touch screen. */
export function WorldAiButton({ label, open, blocked, onToggle }: Readonly<ButtonProps>) {
  const { t } = useI18n();
  return (
    <button type="button" className="panel-close wai-button" aria-label={label} title={label} aria-expanded={open} aria-disabled={blocked != null} onClick={onToggle}>
      {t("worldAi.button")}
    </button>
  );
}

/** What a finished run has to say for itself, null when its results do. */
function outcomeText(run: WorldRun, t: ReturnType<typeof useI18n>["t"]): string | null {
  if (run.error != null) return rpcErrorMessage(run.error, t);
  if (run.reason) return reasonMessage(run.reason, t);
  if (run.nothing) return t(`worldAi.nothing.${run.nothing}`);
  if (run.outcome !== "done") return t(`worldAi.${run.outcome ?? "failed"}`);
  if (run.action === "similar") return run.similar.length === 0 ? t("worldAi.none.similar") : null;
  return run.itemIds.length === 0 ? t("worldAi.none") : null;
}

interface StripProps extends WorldScope {
  blocked: WorldAiBlock;
  /** The sheet has changes that are not saved: a run would read past them. */
  unsaved?: boolean;
  /** The list's: opens what a run found. */
  onShowResults?: () => void;
}

/** The line under the panel's head: what to ask, and how the asking goes. */
export function WorldAiStrip({ projectId, entityId, blocked, unsaved = false, onShowResults }: Readonly<StripProps>) {
  const { t } = useI18n();
  const scope = { projectId, entityId };
  const { run } = useWorldAi(scope);
  const [text, setText] = useState("");
  if (blocked) return <div className="wai-strip"><p className="wai-note">{t(`worldAi.blocked.${blocked}`)}</p></div>;

  const quick: [WorldAction, MessageKey][] = entityId
    ? [["fill", "worldAi.fill"], ["shorten", "worldAi.shorten"]]
    : [["shorten", "worldAi.shortenLong"], ["similar", "worldAi.similar"]];
  const busy = run != null && run.phase !== "over";
  const reads = run?.action === "fill" || run?.action === "ask";
  const found = run?.phase === "over" && !entityId ? run.similar.length || run.itemIds.length : 0;
  const said = run?.phase === "over" ? outcomeText(run, t) : null;

  return (
    <div className="wai-strip">
      {busy ? (
        <div className="wai-line">
          <span className="wai-note" role="status">{t(run.phase === "stopping" ? "worldAi.stopping" : reads ? "worldAi.running.read" : "worldAi.running")}</span>
          <button type="button" className="btn ghost sm" disabled={run.phase === "stopping"} onClick={() => void stopWorldRun(scope)}>{t("worldAi.stop")}</button>
        </div>
      ) : (
        <>
          <form
            className="wai-line"
            onSubmit={(e) => {
              e.preventDefault();
              if (!text.trim() || unsaved) return;
              void startWorldRun(scope, "ask", text.trim());
              setText("");
            }}
          >
            <input
              autoFocus
              value={text}
              maxLength={1000}
              aria-label={t("worldAi.ask.label")}
              placeholder={t(entityId ? "worldAi.ask.sheet" : "worldAi.ask.list")}
              onChange={(e) => setText(e.target.value)}
              onKeyDown={(e) => { if (e.key === "Enter" && e.nativeEvent.isComposing) e.preventDefault(); }}
            />
            <button type="submit" className="btn accent sm" disabled={!text.trim() || unsaved}>{t("worldAi.ask.send")}</button>
          </form>
          <div className="wai-quick">
            {quick.map(([action, label]) => (
              <button key={action} type="button" className="chip" disabled={unsaved} onClick={() => void startWorldRun(scope, action)}>{t(label)}</button>
            ))}
          </div>
          {unsaved && <p className="wai-note">{t("worldAi.unsaved")}</p>}
        </>
      )}
      {run?.phase === "over" && (
        <div className="wai-said" role="status">
          {said && <p>{said}</p>}
          {found > 0 && (
            <p>
              {t(run.similar.length > 0 ? "worldAi.found.similar" : "worldAi.found", { count: found })}{" "}
              {onShowResults && <button type="button" className="link-btn" onClick={onShowResults}>{t("worldAi.found.open")}</button>}
            </p>
          )}
          {run.note && <p>{run.note}</p>}
          {run.omitted > 0 && <p>{t("worldAi.omitted", { count: run.omitted })}</p>}
        </div>
      )}
    </div>
  );
}

/** What a field holds, when it holds anything, and what it would hold. */
export function FieldDiff({ item }: Readonly<{ item: FieldChange }>) {
  return (
    <div className="wai-diff">
      {item.before.value && <del>{item.before.value}</del>}
      <ins>{proposedValue(item)}</ins>
    </div>
  );
}

interface ResultsProps extends Required<WorldScope> {
  /** Fields being edited in the sheet, by fieldSlot: those wait. */
  editing: ReadonlySet<string>;
  /** The element changed: the sheet reads it again. */
  onChanged: () => void | Promise<void>;
  onOpenEvidence?: (evidence: SuggestionEvidence) => void;
}

/** The changes waiting on one element, to take one by one. */
export function WorldAiResults({ projectId, entityId, editing, onChanged, onOpenEvidence }: Readonly<ResultsProps>) {
  const { t } = useI18n();
  const { applied } = useWorldAi({ projectId, entityId });
  const [items, setItems] = useState<FieldChange[]>([]);
  const [left, setLeft] = useState<ReadonlySet<string>>(new Set());
  const [busy, setBusy] = useState(false);
  const [message, setMessage] = useState<string | null>(null);

  const load = useCallback(async () => {
    const { proposals: batches } = await proposals.list(projectId, ["pending", "failed"]);
    return batches.filter((b) => b.purpose === "world_edit").flatMap((b) => b.items)
      .filter(isFieldChange)
      .filter((it) => it.op.entity_id === entityId && (it.status === "pending" || it.status === "failed"));
  }, [projectId, entityId]);
  const [revision, setRevision] = useState(0);
  useEffect(() => {
    let cancelled = false;
    load().then((next) => { if (!cancelled) setItems(next); })
      .catch((e) => { if (!cancelled) setMessage(rpcErrorMessage(e, t)); });
    return () => { cancelled = true; };
  }, [load, revision, t]);
  useEngineEvent<{ project_id?: string }>("proposals-changed", (event) => {
    if (!event.project_id || event.project_id === projectId) setRevision((n) => n + 1);
  });

  const held = (it: FieldChange) => editing.has(fieldSlot(it.before.field, it.before.key));
  const takeable = (it: FieldChange) => !held(it) && it.result.code !== "field_changed";
  const chosen = items.filter((it) => takeable(it) && !left.has(it.id));

  const run = async (work: () => Promise<void>) => {
    setBusy(true);
    setMessage(null);
    try {
      await work();
    } catch (e) {
      setMessage(rpcErrorMessage(e, t));
    } finally {
      setBusy(false);
      setRevision((n) => n + 1);
    }
  };
  const apply = () => run(async () => {
    const res = await proposals.accept(projectId, chosen.map((it) => it.id));
    const done = res.items.filter((it) => it.status === "accepted").map((it) => it.id);
    if (done.length === 0) return;
    setAppliedChanges({ projectId, entityId }, [...applied, ...done]);
    await onChanged();
  });
  const discard = () => run(async () => {
    await proposals.reject(projectId, items.map((it) => it.id));
    clearWorldRun({ projectId, entityId });
  });
  const undo = () => run(async () => {
    const res = await proposals.revertFields(projectId, applied);
    const kept = res.items.filter((it) => it.status !== "pending").length;
    setAppliedChanges({ projectId, entityId }, []);
    if (kept > 0) setMessage(t("worldAi.undo.kept", { count: kept }));
    await onChanged();
  });

  if (items.length === 0 && applied.length === 0 && !message) return null;
  return (
    <section className="sec wai-results" aria-label={t("worldAi.results")}>
      {items.length > 0 && <>
        <h4>{t("worldAi.results")}</h4>
        <ul>
          {items.map((it) => (
            <li key={it.id} data-testid={`world-ai-${it.id}`}>
              <label>
                <input
                  type="checkbox"
                  checked={takeable(it) && !left.has(it.id)}
                  disabled={busy || !takeable(it)}
                  onChange={() => setLeft((cur) => {
                    const next = new Set(cur);
                    if (!next.delete(it.id)) next.add(it.id);
                    return next;
                  })}
                />
                {fieldLabel(it.before, t)}
              </label>
              <FieldDiff item={it} />
              {it.evidence.map((ev, i) => (
                <button key={i} type="button" className="wai-evidence" disabled={!onOpenEvidence} onClick={() => onOpenEvidence?.(ev)}>
                  {ev.breadcrumb && <span>{ev.breadcrumb}</span>} “{ev.quote}”
                </button>
              ))}
              {it.result.code === "field_changed" ? <p className="wai-note">{t("worldAi.changed")}</p>
                : held(it) ? <p className="wai-note">{t("worldAi.editing")}</p>
                : it.result.error ? <p className="wai-note">{it.result.error}</p> : null}
            </li>
          ))}
        </ul>
      </>}
      <div className="wai-take">
        {applied.length > 0 && (
          <div className="wai-line" role="status">
            <span className="wai-note">{t("worldAi.applied", { count: applied.length })}</span>
            <button type="button" className="link-btn" disabled={busy} onClick={() => void undo()}>{t("worldAi.undo")}</button>
            <button type="button" className="attr-del" aria-label={t("common.close")} onClick={() => setAppliedChanges({ projectId, entityId }, [])}><X size={13} /></button>
          </div>
        )}
        {message && <p className="wai-note" role="alert">{message}</p>}
        {items.length > 0 && (
          <div className="wai-line">
            <span className="wai-note">{t("worldAi.results.hint")}</span>
            <button type="button" className="btn ghost sm" disabled={busy} onClick={() => void discard()}>{t("worldAi.discard")}</button>
            <button type="button" className="btn accent sm" disabled={busy || chosen.length === 0} onClick={() => void apply()}>
              {chosen.length === items.length ? t("worldAi.apply") : t("worldAi.applySome", { count: chosen.length })}
            </button>
          </div>
        )}
      </div>
    </section>
  );
}
