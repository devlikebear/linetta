import { StrictMode } from "react";
import { act, fireEvent, render, screen, waitFor } from "@testing-library/react";
import { MemoryRouter } from "react-router-dom";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { readSource } from "../../test/readSource";
import type { AgentHistoryRow, ProviderStatus } from "../../lib/types";

const rpc = vi.hoisted(() => ({
  proposalsList: vi.fn().mockResolvedValue({ proposals: [] }),
  proposalsAccept: vi.fn().mockResolvedValue({ items: [] }),
  providersList: vi.fn(),
  providersUpdateCli: vi.fn(),
  agentUndo: vi.fn(),
  agentRun: vi.fn(),
  agentCancel: vi.fn(),
  agentSteer: vi.fn(),
  agentHistory: vi.fn(),
  agentStartFresh: vi.fn().mockResolvedValue({ ok: true }),
  settingsGet: vi.fn(),
  agentPrompts: vi.fn(),
  agentConversations: vi.fn(),
  agentOpenConversation: vi.fn(),
  agentDeleteConversation: vi.fn(),
  trialStatus: vi.fn(),
  providersQuota: vi.fn().mockResolvedValue({ provider: "", checked_at: 0, limits: [] }),
}));

// What the engine's agent.prompts answers with every tool group on (#133).
const PROMPTS = [
  { name: "draft_current_scene", title: "초고", text: "draft text", slots: ["start"] },
  { name: "check_continuity", title: "점검", text: "continuity text", slots: ["start", "followup"] },
  { name: "fill_story_world", title: "채우기", text: "fill text", slots: ["start"] },
  { name: "suggest_next_scene", title: "다음", text: "next text", slots: ["start"] },
  { name: "review_episode", title: "검수", text: "review text", slots: ["followup"] },
  { name: "close_arc", title: "결산", text: "close arc text", slots: ["longform"] },
];

// Same approach as useMcpChanges.test.tsx: a hoisted listener map standing in
// for Tauri's real event bus, and an `emit` helper that calls the registered
// listener inside `act` so the resulting state update is flushed before the
// assertion runs.
const ev = vi.hoisted(() => ({
  listeners: new Map<string, (e: { payload: unknown }) => void>(),
}));

vi.mock("@tauri-apps/api/event", () => ({
  listen: (event: string, cb: (e: { payload: unknown }) => void) => {
    ev.listeners.set(event, cb);
    return Promise.resolve(() => ev.listeners.delete(event));
  },
}));

vi.mock("../../lib/rpc", () => ({
  providers: { list: rpc.providersList, updateCli: rpc.providersUpdateCli, quota: rpc.providersQuota },
  agent: { undo: rpc.agentUndo, run: rpc.agentRun, cancel: rpc.agentCancel, steer: rpc.agentSteer, history: rpc.agentHistory, startFresh: rpc.agentStartFresh, conversations: rpc.agentConversations, openConversation: rpc.agentOpenConversation, deleteConversation: rpc.agentDeleteConversation, prompts: rpc.agentPrompts },
  settings: { get: rpc.settingsGet },
  proposals: { list: rpc.proposalsList, accept: rpc.proposalsAccept },
  trial: { status: rpc.trialStatus },
}));

// The approval card has its own tests (IllustrationRequestCard.test.tsx);
// here only where the panel puts it matters.
vi.mock("../illustration/IllustrationRequestCard", () => ({
  IllustrationRequestCard: ({ requestId }: { requestId: string }) => <div data-testid="request-card">{requestId}</div>,
}));

vi.mock("../../lib/i18n", () => ({
  // The keys are the contract under test, not the prose, so echo them back.
  useI18n: () => ({
    t: (key: string, vars?: Record<string, string>) =>
      vars
        ? `${key}:${Object.entries(vars)
            .map(([name, value]) => `${name}=${value}`)
            .join(",")}`
        : key,
  }),
}));

import { AgentPanel, splitImages, splitSelections, turnChanges, turnReviewScenes } from "./AgentPanel";

function row(overrides: Partial<ProviderStatus> = {}): ProviderStatus {
  return {
    id: "anthropic",
    auth: "api_key",
    active: true,
    configured: false,
    consented: false,
    ...overrides,
  };
}

/** The text of one function's body, braces included, for the few assertions
 *  that have to read source (see the mount-ref test below).
 *
 *  Brace counting, not a slice to the next declaration: the boundary is the
 *  function's own, so nothing about what sits after it in the file is pinned.
 *  It does not know about braces inside strings, template literals or
 *  comments — fine for the balanced TSX bodies asserted on here, and it
 *  throws rather than returning a wrong span if that ever stops holding. */
function functionBody(src: string, signature: string): string {
  const start = src.indexOf(signature);
  if (start === -1) throw new Error(`${signature} not found in source`);
  const open = src.indexOf("{", start);
  if (open === -1) throw new Error(`${signature} has no body`);
  let depth = 0;
  for (let i = open; i < src.length; i++) {
    if (src[i] === "{") depth++;
    else if (src[i] === "}" && --depth === 0) return src.slice(open, i + 1);
  }
  throw new Error(`unbalanced braces after ${signature}`);
}

const PROJECT_ID = "project-1";
const NODE_ID = "node-1";

function renderPanel(onClose = vi.fn(), initialDraft?: string) {
  return render(
    <MemoryRouter>
      <AgentPanel onClose={onClose} projectId={PROJECT_ID} nodeId={NODE_ID} initialDraft={initialDraft} />
    </MemoryRouter>,
  );
}

function composer() {
  return screen.getByTestId("agent-composer") as HTMLTextAreaElement;
}

/** Types into the composer and presses the given key. Two `act`s — a change
 *  then a keydown — not one, so a controlled-input update and its listener
 *  registration both land before the assertion runs. */
async function type(text: string) {
  await act(async () => {
    fireEvent.change(composer(), { target: { value: text } });
  });
}

async function pressEnter(shiftKey = false) {
  await act(async () => {
    fireEvent.keyDown(composer(), { key: "Enter", shiftKey });
  });
}

/** Renders with a ready (configured + consented) provider and waits for the
 *  log to mount, so message tests can start emitting engine events right
 *  away. */
async function renderReady(onClose = vi.fn(), initialDraft?: string) {
  rpc.providersList.mockImplementation(() =>
    Promise.resolve([row({ configured: true, consented: true })]),
  );
  const view = renderPanel(onClose, initialDraft);
  await screen.findByTestId("agent-log");
  return view;
}

/** Open the panel on a conversation the engine already holds.
 *
 *  Fifteen tests below differ only in the rows they hand back, so the mock and
 *  the render belong together: what a restore test is about is the shape of
 *  the transcript, not the two lines it takes to serve one. */
async function restoreWith(...rows: ReturnType<typeof historyRow>[]) {
  // Ids only have to be unique within one fixture, and typing them out was
  // ceremony in every test below — position says the same thing. A row that
  // names its own id keeps it, for the two tests that assert on one.
  const keyed = rows.map((r, i) => (r.id === "h1" && i > 0 ? { ...r, id: `h${i + 1}` } : r));
  rpc.agentHistory.mockImplementation(() => Promise.resolve(keyed));
  return renderReady();
}

/** The panel at a given work, optionally under StrictMode.
 *
 *  Neither the `/workspace/:id` route nor `<AgentPanel>` is keyed on the
 *  project id, so global search's cross-project jump changes this prop under a
 *  panel that stays mounted — which is the shape of the bug three fix rounds
 *  went into. Rendering it this way is what lets a test reproduce that without
 *  an unmount. StrictMode is on in main.tsx, and one test only fails under it. */
function panelFor(projectId: string, strict = false) {
  const panel = (
    <MemoryRouter>
      <AgentPanel onClose={vi.fn()} projectId={projectId} nodeId={NODE_ID} />
    </MemoryRouter>
  );
  return strict ? <StrictMode>{panel}</StrictMode> : panel;
}

async function renderReadyAt(projectId: string, strict = false) {
  rpc.providersList.mockImplementation(() =>
    Promise.resolve([row({ configured: true, consented: true })]),
  );
  const view = render(panelFor(projectId, strict));
  await screen.findByTestId("agent-log");
  return view;
}

async function jumpTo(view: ReturnType<typeof render>, projectId: string, strict = false) {
  await act(async () => {
    view.rerender(panelFor(projectId, strict));
  });
}

// Every describe below starts from the same clean slate: no mock call counts
// carried over, and no listener still registered from a panel the previous
// test unmounted. Three blocks each declared this identically before it was
// hoisted; a block that needs more still adds its own beforeEach on top.
beforeEach(() => {
  vi.clearAllMocks();
  ev.listeners.clear();
  rpc.agentPrompts.mockResolvedValue({ prompts: PROMPTS });
});

/** The notice lines in the log — the "this run failed", "may still be
 *  running" and "stopped" rows, as distinct from message bubbles and tool
 *  lines. Five describe blocks below each grew their own copy of this. */
function notices(): HTMLElement[] {
  return Array.from(
    screen.getByTestId("agent-log").querySelectorAll<HTMLElement>('[data-testid="agent-notice"]'),
  );
}

/** Assert the log carries exactly one notice, saying `key`.
 *
 *  The count is half the assertion: a restore that says both "this failed"
 *  and "it may still be running" is telling the writer two different stories
 *  about the same turn, and every notice test below is really about which one
 *  survives. */
/** Hand-drive requestAnimationFrame, so a streamed reply reveals under the
 *  test's control instead of the browser's.
 *
 *  `useSmoothStream` reveals a few characters per frame and re-queues, so a
 *  test that asserts on the full text has to run frames until the reveal stops
 *  asking for more — the limit is the bound, not the queue length. Two blocks
 *  below each grew their own copy of this before it was hoisted. */
const frames: FrameRequestCallback[] = [];

function stubFrames() {
  frames.length = 0;
  vi.stubGlobal("requestAnimationFrame", (cb: FrameRequestCallback) => frames.push(cb));
  vi.stubGlobal("cancelAnimationFrame", () => {});
}

async function flushFrames(limit = 40) {
  for (let i = 0; i < limit; i++) {
    const queued = frames.splice(0, frames.length);
    if (queued.length === 0) return;
    await act(async () => {
      for (const cb of queued) cb(i);
    });
  }
}

function expectOneNotice(key: string) {
  const found = notices();
  expect(found).toHaveLength(1);
  expect(found[0].textContent).toBe(key);
  return found[0];
}

/** Emits one wire event.
 *
 *  Every agent.* payload carries `project_id` (#95 Task 7 review round 3) and
 *  the panel refuses anything that does not name the work it is showing, so a
 *  payload written without one gets PROJECT_ID — the project every test here
 *  renders at unless it says otherwise. The tests about one work's events
 *  reaching another's panel pass it explicitly, which is the only way to write
 *  the leak they are pinning. */
async function emit(event: string, payload: unknown) {
  const cb = ev.listeners.get(event);
  if (!cb) throw new Error(`${event} listener was never registered`);
  const named =
    payload && typeof payload === "object" && !("project_id" in payload)
      ? { project_id: PROJECT_ID, ...payload }
      : payload;
  await act(async () => {
    cb({ payload: named });
  });
}

describe("AgentPanel", () => {
  beforeEach(() => {
    vi.clearAllMocks();
    ev.listeners.clear();
    // Task 7 adds an agent.history call on mount. Every existing test in this
    // file renders a panel that neither sets up nor cares about restored
    // history, so it gets an empty conversation by default; tests that do
    // care override this before rendering.
    rpc.agentHistory.mockImplementation(() => Promise.resolve([]));
    // story-assist Phase 2 (2.C.3): the checkContinuity chip's visibility
    // follows this switch. Every existing test gets it on (the default),
    // same as the engine; the one test that cares overrides it.
    rpc.settingsGet.mockImplementation(() => Promise.resolve({ review_tools_enabled: true }));
  });

  it("renders the unconfigured notice when no provider is active at all", async () => {
    // mockImplementation, not mockResolvedValue: a fresh object per call so a
    // second render sharing the mock cannot silently share state (#94 review).
    rpc.providersList.mockImplementation(() => Promise.resolve([]));
    renderPanel();

    expect(await screen.findByTestId("agent-unconfigured")).toBeTruthy();
    expect(screen.queryByTestId("agent-log")).toBeNull();
  });

  it("treats a configured-but-not-consented provider as not ready", async () => {
    // A credential without consent is refused server-side
    // (provider_consent_required) — telling the writer up front beats
    // sending a turn and rendering the error.
    rpc.providersList.mockImplementation(() =>
      Promise.resolve([row({ configured: true, consented: false })]),
    );
    renderPanel();

    expect(await screen.findByTestId("agent-unconfigured")).toBeTruthy();
    expect(screen.queryByTestId("agent-log")).toBeNull();
  });

  it("treats a consented-but-not-configured provider as not ready", async () => {
    rpc.providersList.mockImplementation(() =>
      Promise.resolve([row({ configured: false, consented: true })]),
    );
    renderPanel();

    expect(await screen.findByTestId("agent-unconfigured")).toBeTruthy();
  });

  it("renders the log once the active provider is configured and consented", async () => {
    rpc.providersList.mockImplementation(() =>
      Promise.resolve([row({ configured: true, consented: true })]),
    );
    renderPanel();

    expect(await screen.findByTestId("agent-log")).toBeTruthy();
    expect(screen.queryByTestId("agent-unconfigured")).toBeNull();
  });

  it("renders neither branch while the provider check is in flight", () => {
    // ready starts out unknown (tri-state), not "false" — defaulting to
    // false would flash the unconfigured notice on every open, even for a
    // fully-configured writer.
    rpc.providersList.mockImplementation(() => new Promise(() => {}));
    renderPanel();

    expect(screen.queryByTestId("agent-log")).toBeNull();
    expect(screen.queryByTestId("agent-unconfigured")).toBeNull();
  });

  it("reads readiness off the active row, not row 0, when the active row is ready", async () => {
    // Two rows; the ready one is not first. rows[0] would show the notice
    // even though the active provider is fine.
    rpc.providersList.mockImplementation(() =>
      Promise.resolve([
        row({ id: "openai", active: false, configured: false, consented: false }),
        row({ id: "anthropic", active: true, configured: true, consented: true }),
      ]),
    );
    renderPanel();

    expect(await screen.findByTestId("agent-log")).toBeTruthy();
    expect(screen.queryByTestId("agent-unconfigured")).toBeNull();
  });

  it("does not show a false-ready panel when row 0 is ready but the active row is not", async () => {
    // The direction that matters most: rows[0] is fully ready, but it is not
    // the active provider. Using rows[0] here would render the log for a
    // writer who cannot actually send a turn.
    rpc.providersList.mockImplementation(() =>
      Promise.resolve([
        row({ id: "openai", active: false, configured: true, consented: true }),
        row({ id: "anthropic", active: true, configured: false, consented: false }),
      ]),
    );
    renderPanel();

    expect(await screen.findByTestId("agent-unconfigured")).toBeTruthy();
    expect(screen.queryByTestId("agent-log")).toBeNull();
  });

  it("does not offer provider setup of its own", async () => {
    // Provider choice, key entry, and consent are #94's screen; a second
    // copy here would drift from it.
    rpc.providersList.mockImplementation(() => Promise.resolve([]));
    renderPanel();

    await screen.findByTestId("agent-unconfigured");
    expect(screen.queryAllByRole("textbox")).toHaveLength(0);
    expect(screen.queryAllByRole("checkbox")).toHaveLength(0);
  });

  it("links the unconfigured notice to Settings rather than building a picker", async () => {
    rpc.providersList.mockImplementation(() => Promise.resolve([]));
    renderPanel();

    const link = await screen.findByRole("link");
    expect(link.getAttribute("href")).toBe("/settings");
  });

  it("closes on the close button", async () => {
    rpc.providersList.mockImplementation(() => Promise.resolve([]));
    const onClose = vi.fn();
    renderPanel(onClose);

    await screen.findByTestId("agent-unconfigured");
    screen.getByRole("button", { name: "common.close" }).click();
    expect(onClose).toHaveBeenCalledTimes(1);
  });

  it("stops a click inside the panel from reaching the workspace's selection handler", async () => {
    // Every other right-hand panel stops onMouseDown propagation so clicking
    // inside does not clear the workspace's selection.
    rpc.providersList.mockImplementation(() => Promise.resolve([]));
    const { container } = renderPanel();
    await screen.findByTestId("agent-unconfigured");

    const onMouseDown = vi.fn();
    document.addEventListener("mousedown", onMouseDown);
    const aside = container.querySelector(".agent-panel");
    expect(aside).toBeTruthy();
    aside!.dispatchEvent(new MouseEvent("mousedown", { bubbles: true }));
    document.removeEventListener("mousedown", onMouseDown);
    expect(onMouseDown).not.toHaveBeenCalled();
  });
});

describe("AgentPanel messages and streaming (#95 Task 4)", () => {
  beforeEach(() => {
    vi.clearAllMocks();
    ev.listeners.clear();
    // Task 7 adds an agent.history call on mount. Every existing test in this
    // file renders a panel that neither sets up nor cares about restored
    // history, so it gets an empty conversation by default; tests that do
    // care override this before rendering.
    rpc.agentHistory.mockImplementation(() => Promise.resolve([]));
    // story-assist Phase 2 (2.C.3): the checkContinuity chip's visibility
    // follows this switch. Every existing test gets it on (the default),
    // same as the engine; the one test that cares overrides it.
    rpc.settingsGet.mockImplementation(() => Promise.resolve({ review_tools_enabled: true }));
  });
  afterEach(() => {
    vi.unstubAllGlobals();
  });

  function assistantBubble() {
    return screen.getByTestId("agent-log").querySelector(".msg.bot .msg-bubble");
  }

  it("accumulates agent.delta into one reply", async () => {
    await renderReady();

    await emit("agent-delta", { run_id: "r1", text: "Hello" });
    await emit("agent-delta", { run_id: "r1", text: ", world" });
    // useSmoothStream returns the target verbatim once the run is no longer
    // active, so finishing the turn is the simplest way to assert on the
    // fully-accumulated text without driving the reveal animation by hand.
    await emit("agent-done", { run_id: "r1", usage: { input: 4, output: 6 } });

    const log = screen.getByTestId("agent-log");
    expect(log.querySelectorAll(".msg.bot")).toHaveLength(1);
    expect(assistantBubble()?.textContent).toBe("Hello, world");
  });

  it("reveals the reply a few characters at a time while the run is still streaming", async () => {
    // Same technique as useSmoothStream.test.ts: stub rAF so frames only
    // advance when this test flushes them.
    const frames: FrameRequestCallback[] = [];
    vi.stubGlobal("requestAnimationFrame", (cb: FrameRequestCallback) => {
      frames.push(cb);
      return frames.length;
    });
    vi.stubGlobal("cancelAnimationFrame", () => {});

    await renderReady();
    await emit("agent-delta", { run_id: "r1", text: "x".repeat(100) });

    // Still mid-run: the hook has not been given a chance to catch up yet.
    expect(assistantBubble()?.textContent).not.toBe("x".repeat(100));

    for (let i = 0; i < 40 && frames.length > 0; i++) {
      const due = frames.splice(0, frames.length);
      await act(async () => {
        due.forEach((cb) => cb(0));
      });
    }

    expect(assistantBubble()?.textContent).toBe("x".repeat(100));
  });

  it("ignores events from a run that is not the current one", async () => {
    await renderReady();

    await emit("agent-delta", { run_id: "r1", text: "Real reply" });
    // A second, unrelated run's events arrive interleaved — e.g. a late
    // delivery from a run the writer already abandoned. None of it may
    // touch what is on screen for r1.
    await emit("agent-tool", { run_id: "stale-run", name: "linetta_search_scenes", state: "started" });
    await emit("agent-delta", { run_id: "stale-run", text: "Ghost reply" });
    await emit("agent-done", { run_id: "stale-run", usage: { input: 9, output: 9 } });
    await emit("agent-done", { run_id: "r1", usage: { input: 1, output: 2 } });

    const log = screen.getByTestId("agent-log");
    expect(log.querySelectorAll(".msg.bot")).toHaveLength(1);
    expect(assistantBubble()?.textContent).toBe("Real reply");
  });

  it("renders markdown in a reply", async () => {
    await renderReady();

    await emit("agent-delta", {
      run_id: "r1",
      text: "**bold** and a [link](https://example.com/x)",
    });
    await emit("agent-done", { run_id: "r1", usage: { input: 1, output: 1 } });

    const bubble = assistantBubble();
    expect(bubble?.querySelector("strong")?.textContent).toBe("bold");
    const link = bubble?.querySelector("a");
    expect(link?.getAttribute("href")).toBe("https://example.com/x");
    expect(link?.getAttribute("target")).toBe("_blank");
    expect(link?.getAttribute("rel")).toBe("noreferrer");
  });

});


describe("AgentPanel tool lines and undo (#95 Task 5)", () => {
  beforeEach(() => {
    vi.clearAllMocks();
    ev.listeners.clear();
    // Task 7 adds an agent.history call on mount. Every existing test in this
    // file renders a panel that neither sets up nor cares about restored
    // history, so it gets an empty conversation by default; tests that do
    // care override this before rendering.
    rpc.agentHistory.mockImplementation(() => Promise.resolve([]));
    // story-assist Phase 2 (2.C.3): the checkContinuity chip's visibility
    // follows this switch. Every existing test gets it on (the default),
    // same as the engine; the one test that cares overrides it.
    rpc.settingsGet.mockImplementation(() => Promise.resolve({ review_tools_enabled: true }));
  });

  function toolLines(): HTMLElement[] {
    return Array.from(screen.getByTestId("agent-log").querySelectorAll<HTMLElement>('[data-testid="tool-line"]'));
  }

  // What the engine actually puts in agent.tool's `summary`. Not invented:
  // loop.go's runTool sets it to summarize(call.Arguments) on "started" and
  // summarize(result.Text) on the resolving event, and result.Text is the
  // go-sdk's JSON serialisation of the tool's typed output — every Linetta
  // tool returns a nil *CallToolResult, so the SDK marshals the struct. None
  // of this may reach a writer's screen.
  const ENGINE_ARGS_SUMMARY =
    '{"node_id":"01JQ8Z","text":"비가 내렸다. 그는 우산을 펴지 않았다. 골목 끝에서 누군가 그를 불렀다.","expected_content_version":3}';
  const ENGINE_RESULT_SUMMARY =
    '{"project_id":"01JQ8Y0","node_id":"01JQ8Z1","scene_label":"4-2","brief":"주인공이 기록보관실에서 편지를 발견한다. 그 편지는';

  it("merges the started and done events into one line", async () => {
    await renderReady();

    await emit("agent-tool", { run_id: "r1", name: "linetta_search_manuscript", state: "started" });
    expect(toolLines()).toHaveLength(1);

    await emit("agent-tool", {
      run_id: "r1",
      name: "linetta_search_manuscript",
      state: "done",
      summary: ENGINE_RESULT_SUMMARY,
    });

    // Still one line — the second event resolved the first, it did not add
    // a second row.
    const lines = toolLines();
    expect(lines).toHaveLength(1);
    expect(lines[0].textContent).toBe("agentPanel.tool.read · agentPanel.toolName.linetta_search_manuscript");
  });

  it("puts an illustration request's approval card under its line", async () => {
    await renderReady();
    await emit("agent-tool", { run_id: "r1", name: "linetta_request_illustration", state: "started" });
    expect(screen.queryByTestId("request-card")).toBeNull();
    await emit("agent-tool", {
      run_id: "r1",
      name: "linetta_request_illustration",
      state: "done",
      request_id: "req-1",
    });
    const card = await screen.findByTestId("request-card");
    expect(card).toHaveTextContent("req-1");
    expect(toolLines()[0].nextElementSibling).toBe(card);
  });

  it("names the tool in the writer's language and never shows the engine's summary", async () => {
    // The design spec's own example for this tool is "읽음 · 스토리 컨텍스트".
    // Rendering `summary` gave the writer a project id, a node id and the
    // opening prose of the brief instead, wrapped over several lines of a
    // narrow rail.
    await renderReady();

    await emit("agent-tool", {
      run_id: "r1",
      name: "linetta_get_story_context",
      state: "started",
      summary: '{"project_id":"01JQ8Y0","node_id":"01JQ8Z1"}',
    });
    await emit("agent-tool", {
      run_id: "r1",
      name: "linetta_get_story_context",
      state: "done",
      summary: ENGINE_RESULT_SUMMARY,
      node_ids: ["01JQ8Z1"],
    });

    const text = toolLines()[0].textContent ?? "";
    expect(text).toBe("agentPanel.tool.read · agentPanel.toolName.linetta_get_story_context");
    // Spelled out, because "it happens to equal the string above" would still
    // hold if the label key itself started carrying JSON.
    for (const leak of ["{", "project_id", "node_id", "scene_label", "brief", "01JQ8Z1"]) {
      expect(text, `engine JSON fragment ${leak} reached the DOM`).not.toContain(leak);
    }
  });

  it("does not show the engine's English failure sentence to a Korean writer", async () => {
    await renderReady();

    await emit("agent-tool", { run_id: "r1", name: "linetta_write_scene", state: "started" });
    // agent/tools.go's toolSession.call writes this sentence itself when the
    // turn is cancelled mid-call. It is engine English, not a translated
    // string, and it must not land beside a Korean verb.
    await emit("agent-tool", {
      run_id: "r1",
      name: "linetta_write_scene",
      state: "error",
      summary: "the writer stopped this turn",
    });

    const text = toolLines()[0].textContent ?? "";
    expect(text).toBe("agentPanel.tool.writeFailed · agentPanel.toolName.linetta_write_scene");
    expect(text).not.toContain("the writer stopped");
  });

  it("claims neither a read nor a write for a tool name it does not recognise", async () => {
    // An unrecognised name is most likely a tool the engine gained and
    // lib/agentTools.ts did not. Calling it "읽음" would tell the writer their
    // manuscript was untouched by something that may have deleted a chapter;
    // calling it "씀" would send them hunting for an edit that never
    // happened. The line claims only what is known: a tool ran.
    await renderReady();

    await emit("agent-tool", { run_id: "r1", name: "linetta_delete_chapter", state: "started" });
    expect(toolLines()[0].textContent).toBe("agentPanel.tool.using");

    await emit("agent-tool", { run_id: "r1", name: "linetta_delete_chapter", state: "done", summary: "{}" });
    expect(toolLines()[0].textContent).toBe("agentPanel.tool.used");
    expect(toolLines()[0].textContent).not.toContain("agentPanel.tool.read");
  });

  it("shows a running tool call as still in progress, distinct from a resolved one", async () => {
    await renderReady();

    // The "started" event carries the tool's raw call arguments — for a scene
    // write, the whole body. The line is built from the tool name alone, so
    // none of it can appear whatever the state.
    await emit("agent-tool", {
      run_id: "r1",
      name: "linetta_write_scene",
      state: "started",
      summary: ENGINE_ARGS_SUMMARY,
    });

    const running = toolLines();
    expect(running).toHaveLength(1);
    expect(running[0].textContent).toBe("agentPanel.tool.writing · agentPanel.toolName.linetta_write_scene");
    expect(running[0].textContent).not.toContain("비가 내렸다");
    expect(running[0].className).toContain("tool-running");

    await emit("agent-tool", { run_id: "r1", name: "linetta_write_scene", state: "done", summary: "{}" });

    const resolved = toolLines();
    expect(resolved).toHaveLength(1);
    expect(resolved[0].textContent).toBe("agentPanel.tool.wrote · agentPanel.toolName.linetta_write_scene");
    expect(resolved[0].className).toContain("tool-ok");
  });

  it("never falls back to the started event's raw-arguments text, even if the resolving event carries no summary of its own", async () => {
    await renderReady();

    await emit("agent-tool", {
      run_id: "r1",
      name: "linetta_write_scene",
      state: "started",
      summary: ENGINE_ARGS_SUMMARY,
    });
    // The resolving event, unusually, carries no summary of its own.
    await emit("agent-tool", { run_id: "r1", name: "linetta_write_scene", state: "done" });

    const lines = toolLines();
    expect(lines).toHaveLength(1);
    expect(lines[0].textContent).toBe("agentPanel.tool.wrote · agentPanel.toolName.linetta_write_scene");
    expect(lines[0].textContent).not.toContain("비가 내렸다");
  });

  it("shows an error tool call distinctly from a done one", async () => {
    await renderReady();

    await emit("agent-tool", { run_id: "r1", name: "linetta_write_scene", state: "started" });
    await emit("agent-tool", {
      run_id: "r1",
      name: "linetta_write_scene",
      state: "error",
      summary: '{"error":"version conflict"}',
    });

    const lines = toolLines();
    expect(lines).toHaveLength(1);
    expect(lines[0].textContent).toBe("agentPanel.tool.writeFailed · agentPanel.toolName.linetta_write_scene");
    expect(lines[0].className).toContain("tool-error");
    expect(lines[0].className).not.toContain("tool-ok");
  });

  it("drops tool events from a run that is not the current one", async () => {
    // Task 4's stale-run test asserts only on .msg.bot, so removing
    // acceptRun's guard from the agent-tool handler passed every test until
    // this one. It matters more now that tool lines are visible: a late
    // "done" from an abandoned run would append a row under the current
    // run's transcript carrying the OLD run's batch id — a live undo button
    // for a batch the writer is no longer looking at. Task 6's composer is
    // explicitly required to modify currentRunIdRef, so this needs pinning
    // before that lands.
    await renderReady();

    await emit("agent-tool", { run_id: "r1", name: "linetta_search_manuscript", state: "started" });
    await emit("agent-tool", { run_id: "r1", name: "linetta_search_manuscript", state: "done", summary: "{}" });

    await emit("agent-tool", { run_id: "abandoned", name: "linetta_apply_story_ops", state: "started" });
    await emit("agent-tool", {
      run_id: "abandoned",
      name: "linetta_apply_story_ops",
      state: "done",
      summary: "{}",
      batch_id: "batch-from-an-abandoned-run",
    });

    const lines = toolLines();
    expect(lines).toHaveLength(1);
    expect(lines[0].textContent).toBe("agentPanel.tool.read · agentPanel.toolName.linetta_search_manuscript");
    expect(screen.queryByRole("button", { name: "agentPanel.tool.undo" })).toBeNull();
  });

  it("offers undo only on a line that carries a batch id", async () => {
    await renderReady();

    // A read tool never produces a batch id.
    await emit("agent-tool", { run_id: "r1", name: "linetta_search_manuscript", state: "started" });
    await emit("agent-tool", {
      run_id: "r1",
      name: "linetta_search_manuscript",
      state: "done",
      summary: "{}",
    });

    // A write whose result carried a batch id.
    await emit("agent-tool", { run_id: "r1", name: "linetta_apply_story_ops", state: "started" });
    await emit("agent-tool", {
      run_id: "r1",
      name: "linetta_apply_story_ops",
      state: "done",
      summary: "{}",
      batch_id: "batch-1",
    });

    // The writer stopped this turn mid-commit: the write happened (this is
    // still a write-tool line), but no batch id came back — nothing to
    // undo it with, so no button.
    await emit("agent-tool", { run_id: "r1", name: "linetta_write_scene", state: "started" });
    await emit("agent-tool", {
      run_id: "r1",
      name: "linetta_write_scene",
      state: "error",
      summary: "the writer stopped this turn",
    });

    const lines = toolLines();
    expect(lines).toHaveLength(3);
    expect(lines[0].querySelector("button")).toBeNull();
    expect(lines[1].querySelector("button")?.textContent).toBe("agentPanel.tool.undo");
    expect(lines[2].querySelector("button")).toBeNull();

    // And each still says honestly what kind of call it was.
    expect(lines[0].textContent).toBe("agentPanel.tool.read · agentPanel.toolName.linetta_search_manuscript");
    expect(lines[1].textContent).toBe(
      "agentPanel.tool.wrote · agentPanel.toolName.linetta_apply_story_opsagentPanel.tool.undo",
    );
    expect(lines[2].textContent).toBe("agentPanel.tool.writeFailed · agentPanel.toolName.linetta_write_scene");
  });

  // #112: a scene write/revise resolves with snapshot_id instead of
  // batch_id, and the panel must offer the same undo button for it — the
  // "씀 · 4-2 씬 [되돌리기]" flow the design doc promises, which previously
  // never fired for prose.
  it("offers undo on a line that carries a snapshot id instead of a batch id", async () => {
    await renderReady();

    await emit("agent-tool", { run_id: "r1", name: "linetta_write_scene", state: "started" });
    await emit("agent-tool", {
      run_id: "r1",
      name: "linetta_write_scene",
      state: "done",
      summary: "{}",
      snapshot_id: "snap-1",
    });

    const button = screen.getByRole("button", { name: "agentPanel.tool.undo" });
    expect(button).toBeTruthy();
  });

  it("calls agent.undo with the snapshot id on a scene write line", async () => {
    rpc.agentUndo.mockImplementation(() => Promise.resolve({ ok: true }));
    await renderReady();

    await emit("agent-tool", { run_id: "r1", name: "linetta_write_scene", state: "started" });
    await emit("agent-tool", {
      run_id: "r1",
      name: "linetta_write_scene",
      state: "done",
      summary: "{}",
      snapshot_id: "snap-1",
    });

    const button = screen.getByRole("button", { name: "agentPanel.tool.undo" });
    await act(async () => {
      button.click();
    });

    expect(rpc.agentUndo).toHaveBeenCalledWith(undefined, "snap-1");
    expect(screen.queryByRole("button", { name: "agentPanel.tool.undo" })).toBeNull();
  });

  /** Emits one apply_story_ops call that resolved with a batch id, so the
   *  line under test has an undo button. */
  async function lineWithUndoButton() {
    await emit("agent-tool", { run_id: "r1", name: "linetta_apply_story_ops", state: "started" });
    await emit("agent-tool", {
      run_id: "r1",
      name: "linetta_apply_story_ops",
      state: "done",
      summary: "{}",
      batch_id: "batch-1",
    });
    return screen.getByRole("button", { name: "agentPanel.tool.undo" });
  }

  it("marks the line undone after agent.undo succeeds", async () => {
    rpc.agentUndo.mockImplementation(() => Promise.resolve({ ok: true }));
    await renderReady();

    const button = await lineWithUndoButton();
    await act(async () => {
      button.click();
    });

    expect(rpc.agentUndo).toHaveBeenCalledWith("batch-1", undefined);
    expect(screen.queryByRole("button", { name: "agentPanel.tool.undo" })).toBeNull();
    expect(toolLines()[0].textContent).toBe(
      "agentPanel.tool.wrote · agentPanel.toolName.linetta_apply_story_opsagentPanel.tool.undone",
    );
  });

  it("sends only one agent.undo when the button is clicked twice", async () => {
    // storyops' takeUndoBatch deletes the batch on first use, so a genuine
    // double-fire undoes the batch and then reports agent_undo_unavailable
    // for it — an error message on a line that was just undone successfully.
    let release = () => {};
    rpc.agentUndo.mockImplementation(
      () =>
        new Promise<void>((resolve) => {
          release = resolve;
        }),
    );
    await renderReady();

    const button = await lineWithUndoButton();
    // Two acts, not two clicks in one: a real double-click is two separate
    // tasks with a render between them, which is exactly when `disabled` gets
    // its chance to apply. Both clicks inside one act would be batched and
    // could not tell a guarded button from an unguarded one.
    await act(async () => {
      button.click();
    });
    await act(async () => {
      button.click();
    });

    expect(rpc.agentUndo).toHaveBeenCalledTimes(1);
    await act(async () => {
      release();
    });
    expect(toolLines()[0].textContent).toContain("agentPanel.tool.undone");
  });

  it("explains an expired undo window instead of failing silently", async () => {
    // agent_undo_unavailable: the service keeps only the last 8 undo
    // batches, so this is the ordinary result of a restart or a few more
    // turns, not a mistake the writer made (#94 already mapped and
    // translated this reason code).
    rpc.agentUndo.mockImplementation(() => Promise.reject({ data: { reason: "agent_undo_unavailable" } }));
    await renderReady();

    const button = await lineWithUndoButton();
    await act(async () => {
      button.click();
    });

    // The button is gone — undo is not retryable here — and the translated
    // reason renders beside the line, contiguous with the rest of it.
    expect(screen.queryByRole("button", { name: "agentPanel.tool.undo" })).toBeNull();
    expect(toolLines()[0].textContent).toBe(
      "agentPanel.tool.wrote · agentPanel.toolName.linetta_apply_story_ops errors.agentUndoUnavailable",
    );
    // This must not have escalated into a panel-level error: the log (and
    // this line within it) is still the thing on screen.
    expect(screen.getByTestId("agent-log")).toBeTruthy();
    expect(screen.queryByTestId("agent-unconfigured")).toBeNull();
  });

  it("does not write state back after the writer closes the panel mid-undo", async () => {
    // handleUndo resolves outside any effect, so it cannot use the sibling
    // provider effect's `cancelled` flag; it checks a mount ref instead.
    // Nothing observable distinguishes the two in React 18 — a setState on an
    // unmounted component is silently dropped — so this is asserted the way
    // this codebase asserts other unobservable source facts (see
    // rpcAllowlist.test.ts, coreRoleParity.test.ts).
    //
    // Bounded by handleUndo's own braces, not by whatever function happens to
    // follow it: an earlier revision sliced to the next `useEffect`, which
    // silently pinned handleUndo's position in the file, forbade any other
    // mountedRef-guarding function from being written between the two, and
    // depended on that unrelated effect's exact indentation. Handlers had to
    // be moved away from where they read best to keep it green.
    const src = await readSource("components/agent/AgentPanel.tsx");
    const body = functionBody(src, "function handleUndo(");
    // Both resolution paths, not just the happy one.
    expect(body.match(/if \(!mountedRef\.current\) return;/g) ?? []).toHaveLength(2);
    // Set on mount, not only at declaration: a StrictMode remount runs the
    // cleanup and would otherwise leave the panel permanently "unmounted".
    expect(src).toContain("mountedRef.current = true;");
  });
});

describe("AgentPanel composer, stop, starters, and usage (#95 Task 6)", () => {
  beforeEach(() => {
    vi.clearAllMocks();
    ev.listeners.clear();
    // Task 7 adds an agent.history call on mount. Every existing test in this
    // file renders a panel that neither sets up nor cares about restored
    // history, so it gets an empty conversation by default; tests that do
    // care override this before rendering.
    rpc.agentHistory.mockImplementation(() => Promise.resolve([]));
    // story-assist Phase 2 (2.C.3): the checkContinuity chip's visibility
    // follows this switch. Every existing test gets it on (the default),
    // same as the engine; the one test that cares overrides it.
    rpc.settingsGet.mockImplementation(() => Promise.resolve({ review_tools_enabled: true }));
  });

  function botBubbles(): HTMLElement[] {
    return Array.from(screen.getByTestId("agent-log").querySelectorAll<HTMLElement>(".msg.bot .msg-bubble"));
  }

  it("sends on Enter with the project id, the prompt, and the open editor's node id", async () => {
    rpc.agentRun.mockImplementation(() => Promise.resolve({ run_id: "r1" }));
    await renderReady();

    await type("다음 문단을 이어서 써줘");
    await pressEnter();

    expect(rpc.agentRun).toHaveBeenCalledWith(PROJECT_ID, "다음 문단을 이어서 써줘", NODE_ID, undefined);
    // The composer clears and the writer's own line lands in the log.
    expect(composer().value).toBe("");
    expect(screen.getByTestId("agent-log").querySelector(".msg.user .msg-bubble")?.textContent).toBe(
      "다음 문단을 이어서 써줘",
    );
  });

  it("shows the provider picker under the composer and locks it while a turn runs", async () => {
    rpc.agentRun.mockImplementation(() => Promise.resolve({ run_id: "r1" }));
    await renderReady();

    const picker = screen.getByTestId("agent-provider-select") as HTMLSelectElement;
    expect(picker.value).toBe("anthropic");
    expect(picker.disabled).toBe(false);

    await type("이어서 써줘");
    await pressEnter();

    // The engine resolves the provider when a turn starts; a change mid-turn
    // would not reach this one, so the picker does not pretend it could.
    expect(picker.disabled).toBe(true);
  });

  it("does not send on Shift+Enter", async () => {
    // jsdom does not simulate a browser's native newline-on-Enter behaviour
    // for a plain keydown dispatch, so this cannot assert a "\n" landed in
    // the textarea — only that Shift+Enter is not treated as send (the
    // draft survives untouched, and no run starts).
    await renderReady();

    await type("one");
    await pressEnter(true);

    expect(rpc.agentRun).not.toHaveBeenCalled();
    expect(composer().value).toBe("one");
  });

  it("does not send an empty or whitespace-only draft", async () => {
    await renderReady();

    await type("   ");
    await pressEnter();

    expect(rpc.agentRun).not.toHaveBeenCalled();
  });

  it("swaps the send control for stop once a run starts, and back once it finishes", async () => {
    rpc.agentRun.mockImplementation(() => Promise.resolve({ run_id: "r1" }));
    await renderReady();

    expect(screen.getByTestId("agent-send")).toBeTruthy();
    expect(screen.queryByTestId("agent-stop")).toBeNull();

    await type("써줘");
    await pressEnter();

    expect(screen.queryByTestId("agent-send")).toBeNull();
    expect(screen.getByTestId("agent-stop")).toBeTruthy();

    await emit("agent-done", { run_id: "r1", usage: { input: 1, output: 1 } });

    expect(screen.getByTestId("agent-send")).toBeTruthy();
    expect(screen.queryByTestId("agent-stop")).toBeNull();
  });

  it("cancels the running turn through agent.cancel and keeps the partial reply on screen", async () => {
    rpc.agentRun.mockImplementation(() => Promise.resolve({ run_id: "r1" }));
    rpc.agentCancel.mockImplementation(() => Promise.resolve({ ok: true }));
    await renderReady();

    await type("써줘");
    await pressEnter();
    await emit("agent-delta", { run_id: "r1", text: "여기까지 쓰다가" });

    await act(async () => {
      screen.getByTestId("agent-stop").click();
    });
    expect(rpc.agentCancel).toHaveBeenCalledWith("r1");

    // #93's contract: cancel reaches the in-memory turn, but the partial
    // reply already accumulated stays in the transcript — the composer
    // clearing it would throw away work the writer may want.
    await emit("agent-cancelled", { run_id: "r1" });

    expect(botBubbles()[0]?.textContent).toBe("여기까지 쓰다가");
    expect(screen.getByTestId("agent-send")).toBeTruthy();
  });

  it("renders the translated reason for a synchronous refusal and does not leave the composer stuck on stop", async () => {
    rpc.agentRun.mockImplementation(() => Promise.reject({ data: { reason: "provider_consent_required" } }));
    await renderReady();

    await type("이어서 써줘");
    await pressEnter();

    expect(screen.getByTestId("agent-send-error").textContent).toBe("errors.providerConsentRequired");
    // Never the raw engine message, and never stuck showing stop for a turn
    // that was refused before it ever started.
    expect(screen.queryByTestId("agent-stop")).toBeNull();
    expect(screen.getByTestId("agent-send")).toBeTruthy();
    // The draft is handed back rather than thrown away.
    expect(composer().value).toBe("이어서 써줘");
    // And no phantom turn was added to the log.
    expect(screen.queryByTestId("agent-log")?.querySelector(".msg.user")).toBeNull();
  });

  // story-assist 3.D.3: the Library import dialog's "시작" button lands
  // here with the extraction prompt already typed, the same contract a
  // starter chip has — filled, never sent.
  it("pre-fills the composer from initialDraft without sending", async () => {
    await renderReady(vi.fn(), "회차 순서대로 Story World를 채워줘");
    expect(composer().value).toBe("회차 순서대로 Story World를 채워줘");
    expect(rpc.agentRun).not.toHaveBeenCalled();
  });

  // #133: the chips are the engine's MCP prompts — titles, sentences and
  // order all come from agent.prompts, none from the panel itself.
  it("fills the composer from each starting chip without sending", async () => {
    await renderReady();

    const row = await screen.findByTestId("agent-starters");
    expect(Array.from(row.querySelectorAll("button")).map((b) => b.textContent)).toEqual(["초고", "점검", "채우기", "다음"]);

    await act(async () => {
      screen.getByTestId("agent-starter-draft_current_scene").click();
    });
    expect(rpc.agentRun).not.toHaveBeenCalled();
    expect(composer().value).toBe("draft text");

    await act(async () => {
      screen.getByTestId("agent-starter-fill_story_world").click();
    });
    expect(composer().value).toBe("fill text");
  });

  // The engine leaves out a prompt whose tools the agent does not have (the
  // Review group switched off), so the panel shows only what it is given.
  it("shows only the chips the engine lists", async () => {
    rpc.agentPrompts.mockResolvedValue({ prompts: PROMPTS.filter((p) => p.name === "draft_current_scene") });
    await renderReady();

    expect(await screen.findByTestId("agent-starter-draft_current_scene")).toBeTruthy();
    expect(screen.queryByTestId("agent-starter-check_continuity")).toBeNull();
    expect(screen.queryByTestId("agent-starter-fill_story_world")).toBeNull();
  });

  it("shows no chips when the engine cannot list them", async () => {
    rpc.agentPrompts.mockRejectedValue(new Error("down"));
    await renderReady();
    expect(screen.queryByTestId("agent-starters")).toBeNull();
  });

  it("hides the starting chips once the conversation has a turn in it", async () => {
    rpc.agentRun.mockImplementation(() => Promise.resolve({ run_id: "r1" }));
    await renderReady();

    expect(await screen.findByTestId("agent-starters")).toBeTruthy();

    await type("써줘");
    await pressEnter();

    expect(screen.queryByTestId("agent-starters")).toBeNull();
  });

  it("says when suggestions are waiting and accepts them together", async () => {
    rpc.proposalsList.mockResolvedValueOnce({ proposals: [{ items: [{ id: "i1" }, { id: "i2" }] }] });
    await renderReady();

    expect(screen.getByTestId("agent-proposals").textContent).toContain("count=2");
    await act(async () => {
      screen.getByTestId("agent-proposals-accept").click();
    });
    expect(rpc.proposalsAccept).toHaveBeenCalledWith(PROJECT_ID, ["i1", "i2"]);
    expect(screen.queryByTestId("agent-proposals")).toBeNull();
  });

  it("keeps the review chips within reach after the first turn", async () => {
    rpc.agentRun.mockImplementation(() => Promise.resolve({ run_id: "r1" }));
    await renderReady();
    expect(screen.queryByTestId("agent-followups")).toBeNull();

    await type("써줘");
    await pressEnter();
    await emit("agent-done", { run_id: "r1", usage: { input: 1, output: 1 } });

    const row = screen.getByTestId("agent-followups");
    expect(Array.from(row.querySelectorAll("button")).map((b) => b.textContent)).toEqual(["점검", "검수"]);
    await act(async () => {
      screen.getByTestId("agent-followup-check_continuity").click();
    });
    expect(composer().value).toBe("continuity text");
    expect(screen.queryByTestId("agent-followups")).toBeNull();
  });

  it("shows the turn's token usage after agent.done, with no cost figure", async () => {
    await renderReady();

    await emit("agent-delta", { run_id: "r1", text: "답변" });
    await emit("agent-done", { run_id: "r1", usage: { input: 120, output: 340 } });

    // getAll, not get: the usage line is per finished turn, the same way
    // `tool-line` is per tool call, so a conversation with two turns has two
    // of these. Asserting with getByTestId here would pass today and throw
    // "Found multiple elements" in the next test that sends twice.
    const usage = screen.getAllByTestId("agent-usage");
    expect(usage).toHaveLength(1);
    expect(usage[0].textContent).toBe("agentPanel.usage:input=120,output=340");
    expect(usage[0].textContent).not.toContain("$");
  });

  it("counts what went through the cache as input, and says how much came from it", async () => {
    await renderReady();

    await emit("agent-delta", { run_id: "r1", text: "답변" });
    await emit("agent-done", { run_id: "r1", usage: { input: 4, output: 340, cache_read: 600, cache_write: 96 } });

    // 4 alone is what Claude calls input here; the turn sent 700.
    expect(screen.getByTestId("agent-usage").textContent).toBe("agentPanel.usageCached:input=700,cache=600,output=340");
  });

  it("shows what is left of a subscription, and asks again when a turn ends", async () => {
    rpc.providersQuota.mockResolvedValue({
      provider: "claude-code",
      checked_at: Date.now(),
      limits: [{ window_minutes: 300, remaining: 0.6, spent: 0 }],
    });
    rpc.providersList.mockResolvedValue([row({ id: "claude-code", auth: "cli", configured: true, consented: true })]);
    renderPanel();
    expect(await screen.findByTestId("agent-quota")).toHaveTextContent("quota.remaining:percent=60");
    expect(rpc.providersQuota).toHaveBeenLastCalledWith("claude-code", false);

    await emit("agent-delta", { run_id: "r1", text: "답변" });
    await emit("agent-done", { run_id: "r1", usage: { input: 1, output: 1 } });
    expect(rpc.providersQuota).toHaveBeenLastCalledWith("claude-code", true);
  });

  it("has no gauge for a provider billed by the token", async () => {
    rpc.providersQuota.mockClear();
    await renderReady();
    expect(screen.queryByTestId("agent-quota")).toBeNull();
    expect(rpc.providersQuota).not.toHaveBeenCalled();
  });

  it("renders the second turn's reply after the first is done, in the same mount", async () => {
    // The scenario the acceptRun comment calls out by name: without setting
    // currentRunIdRef.current from agent.run's own response, the second
    // turn's events arrive before anything else names r2 as current, get
    // read as stragglers from an abandoned run, and are dropped — the
    // second reply never appears.
    rpc.agentRun.mockImplementation(() => Promise.resolve({ run_id: "r1" }));
    await renderReady();

    await type("첫 번째 요청");
    await pressEnter();
    await emit("agent-delta", { run_id: "r1", text: "첫 번째 답" });
    await emit("agent-done", { run_id: "r1", usage: { input: 1, output: 1 } });

    rpc.agentRun.mockImplementation(() => Promise.resolve({ run_id: "r2" }));
    await type("두 번째 요청");
    await pressEnter();
    await emit("agent-delta", { run_id: "r2", text: "두 번째 답" });
    await emit("agent-done", { run_id: "r2", usage: { input: 2, output: 2 } });

    const bubbles = botBubbles();
    expect(bubbles).toHaveLength(2);
    expect(bubbles[0].textContent).toBe("첫 번째 답");
    expect(bubbles[1].textContent).toBe("두 번째 답");
  });
});

/** A promise whose settlement this test controls, standing in for the
 *  agent.run round trip. Everything between `agentRun` being called and this
 *  resolving is the "send window": the engine has already minted the run id
 *  and started emitting for it, but the renderer does not know it yet. */
function deferred<T>() {
  let resolve!: (value: T) => void;
  let reject!: (err: unknown) => void;
  const promise = new Promise<T>((res, rej) => {
    resolve = res;
    reject = rej;
  });
  return { promise, resolve, reject };
}

describe("AgentPanel send window and IME composition (#95 Task 6 review)", () => {
  beforeEach(() => {
    vi.clearAllMocks();
    ev.listeners.clear();
    // Task 7 adds an agent.history call on mount. Every existing test in this
    // file renders a panel that neither sets up nor cares about restored
    // history, so it gets an empty conversation by default; tests that do
    // care override this before rendering.
    rpc.agentHistory.mockImplementation(() => Promise.resolve([]));
    // story-assist Phase 2 (2.C.3): the checkContinuity chip's visibility
    // follows this switch. Every existing test gets it on (the default),
    // same as the engine; the one test that cares overrides it.
    rpc.settingsGet.mockImplementation(() => Promise.resolve({ review_tools_enabled: true }));
  });

  function botBubbles(): HTMLElement[] {
    return Array.from(screen.getByTestId("agent-log").querySelectorAll<HTMLElement>(".msg.bot .msg-bubble"));
  }

  /** Runs one complete turn as r1, so the panel's run ref is pointed at a
   *  finished run — the state every send-window hazard needs. */
  async function firstTurn(text = "완성된 첫 답") {
    rpc.agentRun.mockImplementation(() => Promise.resolve({ run_id: "r1" }));
    await renderReady();
    await type("첫 번째 요청");
    await pressEnter();
    await emit("agent-delta", { run_id: "r1", text });
    await emit("agent-done", { run_id: "r1", usage: { input: 1, output: 1 } });
  }

  /** A finished first turn, then a second send whose response is still out.
   *
   *  That is the send window: the panel holds an authoritative run id for r1
   *  and none yet for r2, which is the state every hazard in this block needs.
   *  Resolve or reject the returned promise to close it. */
  async function secondSendPending() {
    await firstTurn();
    const pending = deferred<{ run_id: string }>();
    rpc.agentRun.mockImplementation(() => pending.promise);

    await type("두 번째 요청");
    await pressEnter();
    return pending;
  }

  // Both halves of the guard, one case each. A Japanese writer's Enter
  // confirms a kanji conversion candidate; a Korean writer's commits the
  // trailing syllable. Browsers disagree about which signal they send, and
  // dropping either half leaves the other case sending a half-typed prompt
  // with no keystroke that could have confirmed it instead.
  it.each([
    ["reported as isComposing", { key: "Enter", isComposing: true }, "つづきをかいて"],
    ["reported only as keyCode 229", { key: "Enter", keyCode: 229 }, "이어서 써줘"],
  ])("does not send the Enter that commits a composition %s", async (_label, key, typed) => {
    rpc.agentRun.mockImplementation(() => Promise.resolve({ run_id: "r1" }));
    await renderReady();
    await type(typed as string);
    await act(async () => {
      fireEvent.keyDown(composer(), key as Record<string, unknown>);
    });
    expect(rpc.agentRun).not.toHaveBeenCalled();
    expect(composer().value).toBe(typed);
  });

  it("keeps the chunk that arrived before agent.run's response", async () => {
    const pending = await secondSendPending();
    await emit("agent-delta", { run_id: "r2", text: "두 번째 " });
    await act(async () => {
      pending.resolve({ run_id: "r2" });
    });
    await emit("agent-delta", { run_id: "r2", text: "조각." });
    await emit("agent-done", { run_id: "r2", usage: { input: 2, output: 2 } });

    expect(botBubbles().map((b) => b.textContent)).toEqual(["완성된 첫 답", "두 번째 조각."]);
  });

  it("does not append a straggler from the finished turn to its bubble", async () => {
    const pending = await secondSendPending();
    await emit("agent-delta", { run_id: "r1", text: "  <<유령>>" });
    await act(async () => {
      pending.resolve({ run_id: "r2" });
    });
    await emit("agent-delta", { run_id: "r2", text: "두 번째 답" });
    await emit("agent-done", { run_id: "r2", usage: { input: 2, output: 2 } });

    expect(botBubbles().map((b) => b.textContent)).toEqual(["완성된 첫 답", "두 번째 답"]);
  });

  it("returns the composer to send when the turn fails before agent.run's response", async () => {
    const pending = await secondSendPending();
    await emit("agent-error", { run_id: "r2", reason: "provider_unreachable", message: "dial tcp" });
    await act(async () => {
      pending.resolve({ run_id: "r2" });
    });

    expect(screen.queryByTestId("agent-stop")).toBeNull();
    expect(screen.getByTestId("agent-send")).toBeTruthy();
  });

  it("offers to update Claude Code when the CLI is too old for the model", async () => {
    const pending = await secondSendPending();
    await emit("agent-error", { run_id: "r2", reason: "provider_cli_outdated", message: "claude-code: needs 2.1.290" });
    await act(async () => {
      pending.resolve({ run_id: "r2" });
    });
    rpc.providersUpdateCli.mockImplementation(() => Promise.resolve({ ok: true, version: "2.1.330 (Claude Code)" }));

    expect(screen.getByTestId("agent-notice").textContent).toContain("errors.providerCliOutdated");
    await act(async () => {
      fireEvent.click(screen.getByTestId("update-cli-button"));
    });

    expect(rpc.providersUpdateCli).toHaveBeenCalledTimes(1);
    expect(screen.getByTestId("update-cli-message").textContent).toContain("agentPanel.updatedCli");
  });

  it("shows a usage line per finished turn", async () => {
    await firstTurn();
    rpc.agentRun.mockImplementation(() => Promise.resolve({ run_id: "r2" }));
    await type("두 번째 요청");
    await pressEnter();
    await emit("agent-delta", { run_id: "r2", text: "두 번째 답" });
    await emit("agent-done", { run_id: "r2", usage: { input: 20, output: 40 } });

    expect(screen.getAllByTestId("agent-usage").map((n) => n.textContent)).toEqual([
      "agentPanel.usage:input=1,output=1",
      "agentPanel.usage:input=20,output=40",
    ]);
  });

  it("gives the composer an accessible name, not just a placeholder", async () => {
    await renderReady();
    expect(screen.getByRole("textbox", { name: "agentPanel.composer.label" })).toBe(composer());
  });

  it("surfaces a cancel that actually failed while the turn is still running", async () => {
    rpc.agentRun.mockImplementation(() => Promise.resolve({ run_id: "r1" }));
    rpc.agentCancel.mockImplementation(() => Promise.reject(new Error("engine did not respond")));
    await renderReady();
    await type("써줘");
    await pressEnter();

    await act(async () => {
      screen.getByTestId("agent-stop").click();
    });

    expect(screen.getByTestId("agent-send-error").textContent).toContain("engine did not respond");
    // The turn never ended, so the control is still stop.
    expect(screen.getByTestId("agent-stop")).toBeTruthy();
  });
});

function historyRow(overrides: Partial<AgentHistoryRow> = {}): AgentHistoryRow {
  return {
    id: "h1",
    project_id: PROJECT_ID,
    role: "user",
    status: "done",
    content: "",
    created_at: 1,
    ...overrides,
  };
}


describe("AgentPanel history restore (#95 Task 7)", () => {

  function toolLines(): HTMLElement[] {
    return Array.from(screen.getByTestId("agent-log").querySelectorAll<HTMLElement>('[data-testid="tool-line"]'));
  }


  it("restores a saved conversation from agent.history when the panel opens", async () => {
    await restoreWith(
      historyRow({ role: "user", content: "이어서 써줘" }),
      historyRow({
        role: "tool",
        content: JSON.stringify({
          name: "linetta_search_manuscript",
          summary: '{"raw":"engine json the writer must never see"}',
          ok: true,
        }),
      }),
      historyRow({ role: "assistant", content: "여기까지 썼습니다." }),
    );

    expect(await screen.findByText("이어서 써줘")).toBeTruthy();
    const log = screen.getByTestId("agent-log");
    expect(log.querySelector(".msg.user .msg-bubble")?.textContent).toBe("이어서 써줘");
    expect(log.querySelector(".msg.bot .msg-bubble")?.textContent).toBe("여기까지 썼습니다.");

    const lines = toolLines();
    expect(lines).toHaveLength(1);
    // Same rendering as a live tool line: verb + translated label, never the
    // persisted `summary` field, whatever it was written as.
    expect(lines[0].textContent).toBe("agentPanel.tool.read · agentPanel.toolName.linetta_search_manuscript");
    expect(lines[0].textContent).not.toContain("raw");
    expect(lines[0].textContent).not.toContain("engine json");
  });

  it("marks where the conversation stops going to the agent", async () => {
    await restoreWith(
      historyRow({ role: "user", content: "오래된 말" }),
      historyRow({ role: "assistant", content: "오래된 답" }),
      historyRow({ role: "user", content: "최근 말", replay_start: true }),
      historyRow({ role: "assistant", content: "최근 답" }),
    );

    const notice = await screen.findByText("agentPanel.restore.forgotten");
    const log = screen.getByTestId("agent-log");
    expect(log.textContent?.indexOf("오래된 답")).toBeLessThan(log.textContent!.indexOf("agentPanel.restore.forgotten"));
    expect(log.textContent?.indexOf("agentPanel.restore.forgotten")).toBeLessThan(log.textContent!.indexOf("최근 말"));
    expect(notice.classList.contains("agent-notice-forgotten")).toBe(true);
  });

  it("draws no such line while the whole conversation still goes to the agent", async () => {
    await restoreWith(historyRow({ role: "user", content: "짧은 대화" }));

    expect(await screen.findByText("짧은 대화")).toBeTruthy();
    expect(screen.queryByText("agentPanel.restore.forgotten")).toBeNull();
  });

  it("shows a restored tool call as failed when its ok flag is false", async () => {
    await restoreWith(
      historyRow({ role: "user", content: "확인용" }),
      historyRow({
        role: "tool",
        content: JSON.stringify({ name: "linetta_write_scene", ok: false }),
      }),
    );

    expect(await screen.findByText("확인용")).toBeTruthy();
    const lines = toolLines();
    expect(lines).toHaveLength(1);
    expect(lines[0].textContent).toBe("agentPanel.tool.writeFailed · agentPanel.toolName.linetta_write_scene");
  });

  it("carries a restored tool call's batch id, so undo still works after a restart", async () => {
    rpc.agentUndo.mockImplementation(() => Promise.resolve({ ok: true }));
    await restoreWith(
      historyRow({
        role: "tool",
        content: JSON.stringify({ name: "linetta_apply_story_ops", ok: true, batch_id: "batch-restored" }),
      }),
    );

    const button = await screen.findByRole("button", { name: "agentPanel.tool.undo" });
    await act(async () => {
      button.click();
    });

    expect(rpc.agentUndo).toHaveBeenCalledWith("batch-restored", undefined);
  });

  it("skips a tool row that fails to parse, without blanking the rest of the restored conversation", async () => {
    await restoreWith(
      historyRow({ role: "user", content: "첫 요청" }),
      historyRow({ role: "tool", content: "{not valid json" }),
      historyRow({ role: "assistant", content: "그래도 답은 옵니다" }),
    );

    expect(await screen.findByText("첫 요청")).toBeTruthy();
    const log = screen.getByTestId("agent-log");
    expect(log.querySelector(".msg.bot .msg-bubble")?.textContent).toBe("그래도 답은 옵니다");
    expect(screen.queryAllByTestId("tool-line")).toHaveLength(0);
  });

  it("skips a tool row whose JSON is well-formed but missing the fields a toolEvent needs", async () => {
    await restoreWith(
      historyRow({ role: "user", content: "확인용" }),
      historyRow({ role: "tool", content: JSON.stringify({ summary: "no name or ok field" }) }),
    );

    expect(await screen.findByText("확인용")).toBeTruthy();
    expect(screen.queryAllByTestId("tool-line")).toHaveLength(0);
  });

  it("shows a notice that a turn may still be running when the restored conversation's last row is a user turn", async () => {
    rpc.agentHistory.mockImplementation(() =>
      Promise.resolve([historyRow({ id: "h1", role: "user", content: "아직 안 끝났을 수도" })]),
    );
    await renderReady();

    expect(await screen.findByText("아직 안 끝났을 수도")).toBeTruthy();
    expectOneNotice("agentPanel.restore.mayBeRunning");
  });

  it("does not show the still-running notice once the conversation already has a reply", async () => {
    await restoreWith(
      historyRow({ role: "user", content: "요청" }),
      historyRow({ role: "assistant", content: "완료된 답" }),
    );

    expect(await screen.findByText("완료된 답")).toBeTruthy();
    expect(notices()).toHaveLength(0);
  });

  it("does not show the still-running notice when there is no history at all", async () => {
    rpc.agentHistory.mockImplementation(() => Promise.resolve([]));
    await renderReady();
    // Give the (empty) restore effect a turn to resolve.
    await act(async () => {});

    expect(notices()).toHaveLength(0);
  });
});

describe("AgentPanel wire errors and cancellation (#95 Task 7)", () => {
  beforeEach(() => {
    vi.clearAllMocks();
    ev.listeners.clear();
    rpc.agentHistory.mockImplementation(() => Promise.resolve([]));
  });


  it("renders a translated notice for agent.error and never shows the raw engine message", async () => {
    await renderReady();

    await emit("agent-error", {
      run_id: "r1",
      reason: "provider_unreachable",
      // agent_internal_error carries a raw Go panic here; nothing tied to
      // `message` may ever reach the DOM regardless of the reason.
      message: "dial tcp 1.2.3.4:443: connect: connection refused",
    });

    const notice = expectOneNotice("errors.providerUnreachable");
    // The engine's own message for this reason carries the dial error; only
    // the translated reason may reach the writer.
    expect(notice.textContent).not.toContain("dial tcp");
  });

  it("gives provider_auth_failed a link to Settings, the same shape as the unconfigured notice", async () => {
    await renderReady();

    await emit("agent-error", { run_id: "r1", reason: "provider_auth_failed", message: "401 unauthorized" });

    const notice = notices()[0];
    expect(notice.textContent).toBe("errors.providerAuthFailed agentPanel.openSettings");
    const link = notice.querySelector("a");
    expect(link?.getAttribute("href")).toBe("/settings");
    expect(notice.textContent).not.toContain("401");
  });

  it("keeps a panic value out of the log for agent_internal_error", async () => {
    // Retargeted from agent_busy in the Task 7 review: agent_busy is only ever
    // a synchronous rejection of agent.run (loop.go's Run), never an
    // agent.error notification, and the sendError banner already covers that
    // path. agent_internal_error is a reason the loop really does notify —
    // and the one whose `message` carries a raw Go panic value.
    await renderReady();

    await emit("agent-error", {
      run_id: "r1",
      reason: "agent_internal_error",
      message: "internal error: runtime error: index out of range [3] with length 3",
    });

    expect(notices()[0].textContent).toBe("errors.agentInternalError");
    expect(notices()[0].textContent).not.toContain("index out of range");
  });

  it("degrades to an honest sentence for a reason code the panel does not know", async () => {
    // Latent today — every reason agent.error can carry is mapped — but the
    // fallback must not be `String({data:{reason}})`, which puts the literal
    // text "[object Object]" in front of the writer.
    await renderReady();

    await emit("agent-error", { run_id: "r1", reason: "not_mapped_yet", message: "raw engine sentence" });

    const notice = notices()[0];
    expect(notice.textContent).toBe("errors.unexpectedReason:reason=not_mapped_yet");
    expect(notice.textContent).not.toContain("[object Object]");
    expect(notice.textContent).not.toContain("raw engine sentence");
  });

  it("keeps the partial reply on screen and says the work is kept for agent_iteration_limit", async () => {
    rpc.agentRun.mockImplementation(() => Promise.resolve({ run_id: "r1" }));
    await renderReady();
    await type("길게 써줘");
    await pressEnter();
    await emit("agent-delta", { run_id: "r1", text: "여기까지 진행했습니다" });

    await emit("agent-error", {
      run_id: "r1",
      reason: "agent_iteration_limit",
      message: "stopped after 24 tool calls in one turn",
    });

    const log = screen.getByTestId("agent-log");
    expect(log.querySelector(".msg.bot .msg-bubble")?.textContent).toBe("여기까지 진행했습니다");
    expect(notices()[0].textContent).toBe("errors.agentIterationLimit");
    // The composer is handed back — the writer can send a follow-up.
    expect(screen.getByTestId("agent-send")).toBeTruthy();
  });

  it("ignores an agent.error from a run that is not the current one", async () => {
    rpc.agentRun.mockImplementation(() => Promise.resolve({ run_id: "r1" }));
    await renderReady();
    await type("써줘");
    await pressEnter();

    await emit("agent-error", { run_id: "stale", reason: "provider_unreachable", message: "x" });

    expect(notices()).toHaveLength(0);
    // The real turn is untouched.
    expect(screen.getByTestId("agent-stop")).toBeTruthy();
  });

  it("says so where the turn begins when it leaves more of the conversation out", async () => {
    rpc.agentRun.mockImplementation(() => Promise.resolve({ run_id: "r1" }));
    await renderReady();
    await type("써줘");
    await pressEnter();

    await emit("agent-history-cut", { run_id: "r1" });
    await emit("agent-delta", { run_id: "r1", text: "답변" });
    await emit("agent-done", { run_id: "r1", usage: { input: 1, output: 1 } });

    const notice = screen.getByText("agentPanel.historyCut");
    expect(notice.classList.contains("agent-notice-historyCut")).toBe(true);
    const log = screen.getByTestId("agent-log").textContent!;
    expect(log.indexOf("agentPanel.historyCut")).toBeLessThan(log.indexOf("답변"));
  });

  it("ignores a cut announced for another run", async () => {
    rpc.agentRun.mockImplementation(() => Promise.resolve({ run_id: "r1" }));
    await renderReady();
    await type("써줘");
    await pressEnter();

    await emit("agent-history-cut", { run_id: "other" });

    expect(screen.queryByText("agentPanel.historyCut")).toBeNull();
  });

  it("renders a notice when the turn is cancelled, and keeps the partial reply on screen", async () => {
    rpc.agentRun.mockImplementation(() => Promise.resolve({ run_id: "r1" }));
    rpc.agentCancel.mockImplementation(() => Promise.resolve({ ok: true }));
    await renderReady();
    await type("써줘");
    await pressEnter();
    await emit("agent-delta", { run_id: "r1", text: "여기까지 쓰다가" });

    await act(async () => {
      screen.getByTestId("agent-stop").click();
    });
    await emit("agent-cancelled", { run_id: "r1" });

    const log = screen.getByTestId("agent-log");
    expect(log.querySelector(".msg.bot .msg-bubble")?.textContent).toBe("여기까지 쓰다가");
    expect(notices()[0].textContent).toBe("agentPanel.cancelled");
  });
});

describe("AgentPanel review carry-ins (#95 Task 7)", () => {
  beforeEach(() => {
    vi.clearAllMocks();
    ev.listeners.clear();
    rpc.agentHistory.mockImplementation(() => Promise.resolve([]));
  });

  it("does not surface a stale cancel failure once the turn already ended on its own", async () => {
    // Task 6's review carried this in: handleStop's async rejection handler
    // must compare against turnRunIdRef.current (read fresh, at settle time),
    // not the `turnRunId` state closed over when handleStop was called — that
    // closure equals the captured runId by construction, so a mistaken swap
    // makes the guard a no-op and every stale cancel failure would surface,
    // even a genuinely stale one racing a turn that already finished.
    rpc.agentRun.mockImplementation(() => Promise.resolve({ run_id: "r1" }));
    let releaseCancel: (() => void) | null = null;
    rpc.agentCancel.mockImplementation(
      () =>
        new Promise<void>((_resolve, reject) => {
          releaseCancel = () => reject(new Error("too late, the turn already finished"));
        }),
    );
    await renderReady();
    await type("써줘");
    await pressEnter();

    await act(async () => {
      screen.getByTestId("agent-stop").click();
    });
    // The turn finishes on its own, racing the still-in-flight cancel call.
    await emit("agent-done", { run_id: "r1", usage: { input: 1, output: 1 } });

    await act(async () => {
      releaseCancel?.();
    });

    expect(screen.queryByTestId("agent-send-error")).toBeNull();
  });

  it("keeps an event that arrived during a later-rejected send, instead of losing it forever", async () => {
    // Task 6's review carried this in too: flushSendWindow() (not
    // discardSendWindow(), and not omitted) must run in handleSend's catch
    // branch. Both wrong alternatives leave the held event unapplied here —
    // discarding throws it away, and omitting it leaves pendingSendRef stuck
    // true, so nothing after it is ever processed either.
    //
    // A tool event, not a delta: a replayed delta flips `running` back to
    // true and hands the bubble to useSmoothStream's animated reveal, which
    // needs driven rAF frames to show anything in a test — irrelevant noise
    // for what this test actually checks. A tool line renders straight from
    // state with no animation in between.
    rpc.agentRun.mockImplementation(() => Promise.resolve({ run_id: "r1" }));
    await renderReady();
    await type("첫 번째 요청");
    await pressEnter();
    await emit("agent-done", { run_id: "r1", usage: { input: 1, output: 1 } });

    const pending = deferred<{ run_id: string }>();
    rpc.agentRun.mockImplementation(() => pending.promise);
    await type("두 번째 요청");
    await pressEnter();

    // A tool event for the still-current run r1 arrives while the send
    // window for the (about to be refused) second send is open.
    await emit("agent-tool", { run_id: "r1", name: "linetta_search_manuscript", state: "started" });

    await act(async () => {
      pending.reject({ data: { reason: "provider_consent_required" } });
    });

    // currentRunIdRef was never reassigned (the send failed before a run id
    // existed), so flushSendWindow replays the held event exactly as it
    // would have been judged without the window — onto r1, the still-current
    // run. Losing it (discardSendWindow, or no flush at all) is the bug this
    // test exists to catch.
    expect(screen.getByTestId("agent-log").querySelectorAll('[data-testid="tool-line"]')).toHaveLength(1);
  });

  it("keeps COMPOSER_MAX_HEIGHT in AgentPanel.tsx equal to .cmp-input textarea's max-height in App.css", async () => {
    const tsx = await readSource("components/agent/AgentPanel.tsx");
    const css = await readSource("App.css");

    const tsMatch = tsx.match(/const COMPOSER_MAX_HEIGHT = (\d+);/);
    const cssMatch = css.match(/\.cmp-input textarea \{[^}]*max-height:\s*(\d+)px/);
    if (!tsMatch) throw new Error("COMPOSER_MAX_HEIGHT constant not found in AgentPanel.tsx");
    if (!cssMatch) throw new Error(".cmp-input textarea's max-height not found in App.css");

    expect(cssMatch[1]).toBe(tsMatch[1]);
  });
});

const OTHER_PROJECT_ID = "project-2";

describe("AgentPanel project switch (#95 Task 7 review)", () => {
  beforeEach(() => {
    vi.clearAllMocks();
    ev.listeners.clear();
    rpc.agentHistory.mockImplementation(() => Promise.resolve([]));
  });

  /** Renders a ready panel that can be re-rendered at another project without
   *  unmounting — the actual shape of the bug. Neither the `/workspace/:id`
   *  route nor `<AgentPanel>` is keyed on the project id, so global search's
   *  cross-project jump changes this prop under a panel that stays mounted. */

  it("does not leave one work's conversation on screen after a jump to another", async () => {
    rpc.agentHistory.mockImplementation((projectId: string) =>
      Promise.resolve(
        projectId === PROJECT_ID
          ? [historyRow({ id: "a1", run_id: "run-a", role: "user", content: "A작품의 사적인 대화" })]
          : [historyRow({ id: "b1", run_id: "run-b", role: "user", content: "B작품의 요청" })],
      ),
    );
    const view = await renderReadyAt(PROJECT_ID);
    expect(await screen.findByText("A작품의 사적인 대화")).toBeTruthy();

    await jumpTo(view, OTHER_PROJECT_ID);

    expect(await screen.findByText("B작품의 요청")).toBeTruthy();
    // The whole point: A's words are not sitting in B's log, interleaved and
    // unlabelled, for the writer or anyone reading over their shoulder.
    expect(screen.queryByText("A작품의 사적인 대화")).toBeNull();
    expect(screen.getByTestId("agent-log").textContent).not.toContain("A작품");
    // Both histories end on an unanswered user row, so both restores add the
    // "may still be running" notice. Two of them under one fixed id is the
    // duplicate React key that let the two conversations interleave.
    expect(notices()).toHaveLength(1);
  });

  it("does not install a turn sent for the previous work into the new work's panel", async () => {
    const pending = deferred<{ run_id: string }>();
    rpc.agentRun.mockImplementation(() => pending.promise);
    const view = await renderReadyAt(PROJECT_ID);
    await type("A작품에만 보낸 요청");
    await pressEnter();

    // The writer jumps to another work before agent.run's response lands. The
    // turn is real and still running in the engine — nothing here can stop it.
    await jumpTo(view, OTHER_PROJECT_ID);
    await act(async () => {
      pending.resolve({ run_id: "run-a" });
    });

    const log = screen.getByTestId("agent-log");
    expect(log.textContent).not.toContain("A작품에만 보낸 요청");
    // And the composer belongs to the new work: it must not be left showing
    // stop for a turn the writer can no longer see.
    expect(screen.getByTestId("agent-send")).toBeTruthy();
    expect(screen.queryByTestId("agent-stop")).toBeNull();
  });

  it("refuses events from a run the writer left behind, instead of adopting them", async () => {
    rpc.agentRun.mockImplementation(() => Promise.resolve({ run_id: "run-a" }));
    const view = await renderReadyAt(PROJECT_ID);
    await type("A작품 요청");
    await pressEnter();

    await jumpTo(view, OTHER_PROJECT_ID);
    // A tool event, not a delta, so it renders straight from state with no
    // useSmoothStream animation in between — same reasoning as the send-window
    // carry-in test above.
    await emit("agent-tool", { run_id: "run-a", name: "linetta_write_scene", state: "started" });

    // currentRunIdRef was cleared by the switch, so without naming the
    // abandoned run acceptRun's first-wins null check would adopt this event
    // as the new work's own turn.
    expect(screen.queryAllByTestId("tool-line")).toHaveLength(0);
  });
});

describe("AgentPanel restored turn status (#95 Task 7 review)", () => {


  it("says a restored turn failed, instead of restoring it as a finished reply", async () => {
    // The engine stamps every row of a provider-failed turn "failed"
    // (transcript.go's markRun, from loop.go's endWithError). Live, the
    // writer saw agent.error under this partial text; restored, `status` is
    // the only trace of it left.
    await restoreWith(
      historyRow({ run_id: "r1", role: "user", content: "이어서 써줘", status: "failed" }),
      historyRow({ run_id: "r1", role: "assistant", content: "여기까지 쓰다가", status: "failed" }),
    );

    expect(await screen.findByText("여기까지 쓰다가")).toBeTruthy();
    expectOneNotice("agentPanel.restore.failed");
  });

  it("leaves an iteration-limit turn unlabelled, and hedges it as maybe-running — which it always will", async () => {
    // THE SHAPE HERE IS THE ONE THE ENGINE ACTUALLY WRITES, and the version of
    // this test that shipped in review round 1 had it wrong: it ended the run
    // on an assistant row and asserted no notice at all, which made the wall
    // look covered. loop.go cannot produce that ordering.
    //
    //   - appendAssistant runs BEFORE the tool loop, so the partial reply's row
    //     is written first (loop.go:241).
    //   - endAtWall returns from inside that loop, right after a runTool
    //     (loop.go:285), or immediately after it (loop.go:293).
    //   - endWithReason, which endAtWall delegates to, appends no row at all —
    //     it stamps the existing ones and notifies.
    //   - the in-loop cap check (loop.go:263) can never be the one that fires:
    //     toolCalls is unchanged since the post-loop check of the previous
    //     iteration, which would already have returned.
    //
    // So a wall-ended run's LAST row is always a `tool` row stamped "done".
    //
    // Two things follow, and this test pins both:
    //
    //   1. endNoticeVariant leaves it unlabelled, which is right and
    //      deliberate: those tool calls really ran and that partial reply is
    //      real work. A failure notice under it would say something untrue
    //      about the writer's manuscript.
    //   2. turnMayBeRunning returns true, because the last row is not an
    //      assistant row — so the panel hedges "이 요청이 아직 진행 중일 수
    //      있습니다" under a turn the engine definitively stopped. Not
    //      sometimes: 100% of wall-ended turns, every time. Round 2's report
    //      recorded this as a possibility (N2); it is a certainty.
    //
    // The behaviour is NOT fixed here, and the notice is asserted rather than
    // wished away. The transcript stamps a wall "done" — byte-identical to an
    // abandoned turn that ended on a resolved tool call, which is the case the
    // hedge exists for — so the panel genuinely cannot tell them apart. Closing
    // it needs the engine to say which one it was: a run-status RPC, or a
    // distinct status for the wall. The plan adds neither.
    await restoreWith(
      historyRow({ run_id: "r1", role: "user", content: "많이 해줘", status: "done" }),
      historyRow({ run_id: "r1", role: "assistant", content: "24개까지 했습니다", status: "done" }),
      historyRow({
        run_id: "r1",
        role: "tool",
        content: JSON.stringify({ name: "linetta_write_scene", ok: true }),
        status: "done",
      }),
    );

    expect(await screen.findByText("24개까지 했습니다")).toBeTruthy();
    const found = notices();
    // No failure notice: the wall's rows stay "done" on purpose.
    expect(found.map((n) => n.textContent)).not.toContain("agentPanel.restore.failed");
    // And the gap, stated: one hedge, about a turn that is over.
    expect(found).toHaveLength(1);
    expect(found[0].textContent).toBe("agentPanel.restore.mayBeRunning");
  });

  it("says a restored turn was cancelled", async () => {
    await restoreWith(
      historyRow({ run_id: "r1", role: "user", content: "써줘", status: "cancelled" }),
      historyRow({ run_id: "r1", role: "assistant", content: "쓰다 말았습니다", status: "cancelled" }),
    );

    expect(await screen.findByText("쓰다 말았습니다")).toBeTruthy();
    expect(notices()[0].textContent).toBe("agentPanel.cancelled");
  });

  it("marks only the run that failed when an earlier turn succeeded before it", async () => {
    await restoreWith(
      historyRow({ run_id: "r1", role: "user", content: "첫 요청", status: "done" }),
      historyRow({ run_id: "r1", role: "assistant", content: "첫 답변", status: "done" }),
      historyRow({ run_id: "r2", role: "user", content: "두 번째 요청", status: "failed" }),
    );

    expect(await screen.findByText("두 번째 요청")).toBeTruthy();
    // One notice, for r2 only — and no "may still be running" hedge, since
    // the failed status already says how that turn ended.
    expectOneNotice("agentPanel.restore.failed");
  });

  it("shows the still-running notice when the conversation ends on a resolved tool call", async () => {
    // The abandoned turn the "last row is a user row" test missed: the engine
    // died after a tool call resolved but before the model produced final
    // text, so no markRun ever ran and the last row is a tool row.
    await restoreWith(
      historyRow({ run_id: "r1", role: "user", content: "고쳐줘", status: "done" }),
      historyRow({
        run_id: "r1",
        role: "tool",
        content: JSON.stringify({ name: "linetta_write_scene", ok: true }),
        status: "done",
      }),
    );

    expect(await screen.findByText("고쳐줘")).toBeTruthy();
    expectOneNotice("agentPanel.restore.mayBeRunning");
  });

  it("does not hedge that a cancelled turn may still be running", async () => {
    await restoreWith(
      historyRow({ run_id: "r1", role: "user", content: "그만", status: "cancelled" }),
    );

    expect(await screen.findByText("그만")).toBeTruthy();
    expectOneNotice("agentPanel.cancelled");
  });

  it("skips a tool row whose content is the JSON literal null", async () => {
    // JSON.parse("null") succeeds and yields null — the one malformed shape
    // that gets past the try/catch, and the one the brief named.
    await restoreWith(
      historyRow({ run_id: "r1", role: "user", content: "확인용" }),
      historyRow({ run_id: "r1", role: "tool", content: "null" }),
      historyRow({ run_id: "r1", role: "assistant", content: "그래도 답은 옵니다" }),
    );

    expect(await screen.findByText("확인용")).toBeTruthy();
    expect(screen.getByTestId("agent-log").querySelector(".msg.bot .msg-bubble")?.textContent).toBe(
      "그래도 답은 옵니다",
    );
    expect(screen.queryAllByTestId("tool-line")).toHaveLength(0);
  });
});

describe("AgentPanel abandoned send fence (#95 Task 7 review round 2)", () => {
  // Stand-in animation frames. jsdom's own requestAnimationFrame never runs
  // inside `act`, so a delta that IS wrongly adopted renders an empty bubble
  // and hides the prose it leaked — which is exactly why round 1's tests used
  // tool events and missed this. Driving the frames by hand makes
  // useSmoothStream finish its reveal synchronously, so the assertion can
  // read the sentence that should never have been on screen.

  beforeEach(() => {
    vi.clearAllMocks();
    ev.listeners.clear();
    rpc.agentHistory.mockImplementation(() => Promise.resolve([]));
    stubFrames();
  });

  afterEach(() => {
    vi.unstubAllGlobals();
  });


  it("refuses a delta for a send it left behind, instead of streaming that work's prose into another's log", async () => {
    const pending = deferred<{ run_id: string }>();
    rpc.agentRun.mockImplementation(() => pending.promise);
    const view = await renderReadyAt(PROJECT_ID);
    await type("A작품 요청");
    await pressEnter();

    // The writer jumps away while agent.run is still in flight. The run id is
    // unknown here — that is the whole gap — and the switch has already closed
    // the window that would otherwise have held this event until it was known.
    await jumpTo(view, OTHER_PROJECT_ID);
    await emit("agent-delta", { run_id: "run-a", text: "A작품에만 있던 은밀한 문장" });
    await flushFrames();

    const log = screen.getByTestId("agent-log");
    expect(log.querySelectorAll(".msg.bot")).toHaveLength(0);
    expect(log.textContent).not.toContain("A작품에만 있던 은밀한 문장");

    // And still refused once the send finally lands and names the run.
    await act(async () => {
      pending.resolve({ run_id: "run-a" });
    });
    await emit("agent-delta", { run_id: "run-a", text: "이어지는 문장" });
    await flushFrames();
    expect(screen.getByTestId("agent-log").textContent).not.toContain("이어지는 문장");
  });

  it("holds a second send until the abandoned one settles, instead of racing it", async () => {
    const first = deferred<{ run_id: string }>();
    const second = deferred<{ run_id: string }>();
    rpc.agentRun
      .mockImplementationOnce(() => first.promise)
      .mockImplementationOnce(() => second.promise);
    const view = await renderReadyAt(PROJECT_ID);
    await type("A작품 요청");
    await pressEnter();
    expect(rpc.agentRun).toHaveBeenCalledTimes(1);

    await jumpTo(view, OTHER_PROJECT_ID);
    await type("B작품 요청");
    await pressEnter();

    // Sending now would leave two round trips outstanding whose responses can
    // land in either order, each overwriting the other's run id.
    expect(rpc.agentRun).toHaveBeenCalledTimes(1);
    expect(composer().value).toBe("B작품 요청");
    expect((screen.getByTestId("agent-send") as HTMLButtonElement).disabled).toBe(true);

    await act(async () => {
      first.resolve({ run_id: "run-a" });
    });

    // The fence lifts the moment the abandoned send settles.
    expect((screen.getByTestId("agent-send") as HTMLButtonElement).disabled).toBe(false);
    await pressEnter();
    expect(rpc.agentRun).toHaveBeenCalledTimes(2);
    await act(async () => {
      second.resolve({ run_id: "run-b" });
    });
    expect(screen.getByTestId("agent-log").textContent).toContain("B작품 요청");
  });

  it("does not install a send from a work the writer left and came back to", async () => {
    const first = deferred<{ run_id: string }>();
    const second = deferred<{ run_id: string }>();
    rpc.agentRun
      .mockImplementationOnce(() => first.promise)
      .mockImplementationOnce(() => second.promise);
    const view = await renderReadyAt(PROJECT_ID);
    await type("첫 번째 요청");
    await pressEnter();

    // Away and back: the project id matches again by the time the stale
    // response lands, so comparing project ids alone cannot tell the two apart.
    await jumpTo(view, OTHER_PROJECT_ID);
    await jumpTo(view, PROJECT_ID);
    await type("두 번째 요청");
    await pressEnter();

    await act(async () => {
      first.resolve({ run_id: "run-stale" });
    });
    const log = () => screen.getByTestId("agent-log");
    expect(log().textContent).not.toContain("첫 번째 요청");
    expect(screen.queryByTestId("agent-stop")).toBeNull();

    // The second send is the one this panel is actually waiting on. (Fenced,
    // it was held above and this press is what sends it; unfenced it went out
    // already and the composer is empty, making this a no-op — either way
    // exactly one turn is outstanding from here.)
    await pressEnter();
    await act(async () => {
      second.resolve({ run_id: "run-new" });
    });

    expect(log().textContent).toContain("두 번째 요청");
    expect(log().textContent).not.toContain("첫 번째 요청");
    // The new run's events render, and stop targets the new run.
    await emit("agent-tool", { run_id: "run-new", name: "linetta_write_scene", state: "started" });
    expect(screen.queryAllByTestId("tool-line")).toHaveLength(1);
    await act(async () => {
      fireEvent.click(screen.getByTestId("agent-stop"));
    });
    expect(rpc.agentCancel).toHaveBeenCalledWith("run-new");
  });
});

describe("AgentPanel restore notice boundaries (#95 Task 7 review round 2)", () => {


  it("still says how a run ended when its last row is a tool row the panel cannot parse", async () => {
    // Skipping the unparseable LINE must not also skip the notice saying the
    // run failed — the row is unreadable, its status is not.
    await restoreWith(
      historyRow({ run_id: "r1", role: "user", content: "실패한 요청", status: "failed" }),
      historyRow({ run_id: "r1", role: "tool", content: "{잘린 JSON", status: "failed" }),
    );

    expect(await screen.findByText("실패한 요청")).toBeTruthy();
    expect(screen.queryAllByTestId("tool-line")).toHaveLength(0);
    expect(notices()).toHaveLength(1);
    expect(notices()[0].textContent).toBe("agentPanel.restore.failed");
  });

  it("gives each run's end notice its own key, so two of them cannot collide", async () => {
    const consoleError = vi.spyOn(console, "error").mockImplementation(() => {});
    await restoreWith(
      historyRow({ run_id: "r1", role: "user", content: "첫 요청", status: "failed" }),
      historyRow({ run_id: "r2", role: "user", content: "둘째 요청", status: "cancelled" }),
    );

    expect(await screen.findByText("첫 요청")).toBeTruthy();
    expect(notices().map((n) => n.textContent)).toEqual([
      "agentPanel.restore.failed",
      "agentPanel.cancelled",
    ]);
    // A fixed id here is what turned the missing project reset into two
    // interleaved conversations rather than a visibly stale one.
    const logged = consoleError.mock.calls.map((args) => args.join(" ")).join("\n");
    expect(logged).not.toContain("same key");
    consoleError.mockRestore();
  });
});

describe("AgentPanel project ownership on the wire (#95 Task 7 review round 3)", () => {
  // Same hand-driven frames as the round-2 block: jsdom's requestAnimationFrame
  // never runs inside `act`, so a delta that IS wrongly adopted renders an
  // empty bubble and hides the prose it leaked.

  beforeEach(() => {
    vi.clearAllMocks();
    ev.listeners.clear();
    rpc.agentHistory.mockImplementation(() => Promise.resolve([]));
    rpc.providersList.mockImplementation(() =>
      Promise.resolve([row({ configured: true, consented: true })]),
    );
    stubFrames();
  });

  afterEach(() => {
    vi.unstubAllGlobals();
  });


  function log() {
    return screen.getByTestId("agent-log");
  }

  it("refuses another work's delta on a panel that was only just mounted", async () => {
    // The mount boundary. A turn is running for A; the writer closes the agent
    // panel (Workspace unmounts it), jumps to B, and opens it again. The fresh
    // mount has an empty abandonedRunsRef, a null currentRunIdRef and no
    // fence, so every client-side guard this panel has grown over three review
    // rounds starts out knowing nothing — and A's next delta is the first
    // event it sees.
    rpc.agentRun.mockImplementation(() => Promise.resolve({ run_id: "run-a" }));
    const first = await renderReadyAt(PROJECT_ID);
    await type("A작품 요청");
    await pressEnter();
    await act(async () => {
      first.unmount();
    });

    await renderReadyAt(OTHER_PROJECT_ID);
    await emit("agent-delta", {
      run_id: "run-a",
      project_id: PROJECT_ID,
      text: "A작품에만 있던 은밀한 문장",
    });
    await flushFrames();

    expect(log().querySelectorAll(".msg.bot")).toHaveLength(0);
    expect(log().textContent).not.toContain("A작품에만 있던 은밀한 문장");
  });

  it("refuses another work's tool and terminal events on a freshly mounted panel", async () => {
    // The same boundary for the events that are not prose: a tool line in the
    // wrong log names work the writer did not ask for, and a terminal event
    // hands the composer a turn that is not theirs.
    await renderReadyAt(OTHER_PROJECT_ID);
    await emit("agent-tool", {
      run_id: "run-a",
      project_id: PROJECT_ID,
      name: "linetta_write_scene",
      state: "started",
    });
    await emit("agent-error", {
      run_id: "run-a",
      project_id: PROJECT_ID,
      reason: "agent_internal_error",
      message: "",
    });
    await emit("agent-cancelled", { run_id: "run-a", project_id: PROJECT_ID });

    expect(screen.queryAllByTestId("tool-line")).toHaveLength(0);
    expect(screen.queryAllByTestId("agent-notice")).toHaveLength(0);
  });

  it("refuses another work's delta after its send was refused, not just after it was named", async () => {
    // The catch branch lowers the fence with nothing named: on a rejection no
    // run id was ever minted, so clearOrphanedSend() runs and abandonedRunsRef
    // gains nothing. From that instant the null-adopt path is open again, and
    // an event for the abandoned work's run has no client-side guard left to
    // meet.
    const pending = deferred<{ run_id: string }>();
    rpc.agentRun.mockImplementation(() => pending.promise);
    const view = await renderReadyAt(PROJECT_ID);
    await type("A작품 요청");
    await pressEnter();

    await jumpTo(view, OTHER_PROJECT_ID);
    await act(async () => {
      pending.reject(new Error("provider went away"));
    });

    await emit("agent-delta", {
      run_id: "run-a",
      project_id: PROJECT_ID,
      text: "A작품에만 있던 다른 문장",
    });
    await flushFrames();

    expect(log().querySelectorAll(".msg.bot")).toHaveLength(0);
    expect(log().textContent).not.toContain("A작품에만 있던 다른 문장");
    // And the refusal itself is still not reported in the work the writer is
    // now looking at (round 1's rule, unchanged).
    expect(log().textContent).not.toContain("A작품 요청");
  });

  it("keeps the send button's disabled mirror in step with the fence under StrictMode", async () => {
    // React double-invokes the render body and discards the first pass's
    // queued state updates — but not its ref mutations, and the reset's own
    // discardSendWindow() clears pendingSendRef in that same body. A raise
    // conditioned on pendingSendRef alone therefore lands only in the pass
    // that is thrown away: the ref fence still refuses (nothing leaks) but the
    // button says the writer may send, and pressing it does nothing.
    const pending = deferred<{ run_id: string }>();
    rpc.agentRun.mockImplementation(() => pending.promise);
    const view = await renderReadyAt(PROJECT_ID, true);
    await type("A작품 요청");
    await pressEnter();
    expect(rpc.agentRun).toHaveBeenCalledTimes(1);

    await jumpTo(view, OTHER_PROJECT_ID, true);
    await type("B작품 요청");

    expect((screen.getByTestId("agent-send") as HTMLButtonElement).disabled).toBe(true);
    // The affordance and the behaviour have to agree: a live-looking button
    // that swallows the press is the failure this mirror exists to prevent.
    await pressEnter();
    expect(rpc.agentRun).toHaveBeenCalledTimes(1);
    expect(composer().value).toBe("B작품 요청");

    // And it comes back the moment the abandoned send settles.
    await act(async () => {
      pending.resolve({ run_id: "run-a" });
    });
    expect((screen.getByTestId("agent-send") as HTMLButtonElement).disabled).toBe(false);
  });

  it("still refuses a named abandoned run once the writer jumps back to its work", async () => {
    // A → B → A. The project check cannot help here: the event names the work
    // now on screen, and it is telling the truth. abandonedRunsRef is the only
    // thing that knows this run's bubble is gone — restored from history
    // instead — so this is what keeps it pinned now that the wire says whose
    // an event is.
    rpc.agentRun.mockImplementation(() => Promise.resolve({ run_id: "run-a" }));
    const view = await renderReadyAt(PROJECT_ID);
    await type("A작품 요청");
    await pressEnter();

    await jumpTo(view, OTHER_PROJECT_ID);
    await jumpTo(view, PROJECT_ID);
    await emit("agent-tool", {
      run_id: "run-a",
      project_id: PROJECT_ID,
      name: "linetta_write_scene",
      state: "started",
    });

    expect(screen.queryAllByTestId("tool-line")).toHaveLength(0);
  });

  it("still fences an unnamed abandoned send once the writer jumps back to its work", async () => {
    // The same A → B → A shape while the run id is still in the post. The
    // event names the work on screen, currentRunIdRef is null, and nothing is
    // in abandonedRunsRef yet — orphanedSendRef is the only refusal left, and
    // it has to survive the second switch to give it.
    const pending = deferred<{ run_id: string }>();
    rpc.agentRun.mockImplementation(() => pending.promise);
    const view = await renderReadyAt(PROJECT_ID);
    await type("A작품 요청");
    await pressEnter();

    await jumpTo(view, OTHER_PROJECT_ID);
    await jumpTo(view, PROJECT_ID);
    await emit("agent-delta", {
      run_id: "run-a",
      project_id: PROJECT_ID,
      text: "이름이 아직 붙지 않은 문장",
    });
    await flushFrames();

    expect(log().querySelectorAll(".msg.bot")).toHaveLength(0);
    expect(log().textContent).not.toContain("이름이 아직 붙지 않은 문장");
  });
});

describe("AgentPanel ownership ordering (#95 Task 7 final review)", () => {
  // Two orderings the 94 tests above did not pin. Both mutations leave the
  // whole suite green, and both reopen a leak the branch spent six rounds
  // closing — which is the point: the ordering IS the fix, and an invariant
  // that only holds by accident holds until the next refactor.
  beforeEach(() => {
    vi.clearAllMocks();
    ev.listeners.clear();
    rpc.agentHistory.mockImplementation(() => Promise.resolve([]));
    rpc.providersList.mockImplementation(() =>
      Promise.resolve([row({ configured: true, consented: true })]),
    );
  });

  it("refuses another work's event during a send instead of holding it for the flush", async () => {
    // The project check must run AHEAD of the send window, not behind it.
    // Swapping those two lines in whileNotSending leaves every other test in
    // this file green, because the window is normally empty — and it reopens
    // the cross-work leak through a door no ref can reach:
    //
    // The panel is freshly mounted in A (the writer closed it during a turn in
    // B, so nothing here remembers B). The writer sends in A, which opens the
    // send window. B's turn — still running, still emitting — lands a tool
    // event. Buffered, if the window is consulted first, and buffered as
    // `() => apply(payload)`, which calls the handler directly and never
    // re-asks whose event it is. A's send is then refused, flushSendWindow()
    // replays it, and acceptRun adopts B's run because currentRunIdRef is null.
    // B's tool line, in A's conversation.
    const pending = deferred<{ run_id: string }>();
    rpc.agentRun.mockImplementation(() => pending.promise);
    await renderReadyAt(PROJECT_ID);
    await type("A작품 요청");
    await pressEnter();

    await emit("agent-tool", {
      run_id: "run-b",
      project_id: OTHER_PROJECT_ID,
      name: "linetta_undo_last_change",
      state: "started",
    });
    await act(async () => {
      pending.reject({ data: { reason: "provider_not_configured" } });
    });

    expect(screen.queryAllByTestId("tool-line")).toHaveLength(0);
    expect(screen.getByTestId("agent-log").textContent).not.toContain(
      "agentPanel.toolName.linetta_undo_last_change",
    );
  });

  it("lowers the fence when the send it left behind is refused, not only when it succeeds", async () => {
    // clearOrphanedSend() in handleSend's CATCH, specifically. Removing it
    // from only that site leaves all 94 tests green — the resolve site catches
    // the other half — and the send button is then disabled for the life of
    // the mount, with no way back: a cross-project jump does not unmount the
    // panel, so only closing and reopening the whole panel recovers.
    const pending = deferred<{ run_id: string }>();
    rpc.agentRun.mockImplementation(() => pending.promise);
    const view = await renderReadyAt(PROJECT_ID);
    await type("A작품 요청");
    await pressEnter();

    // The jump raises the fence and clears the token, so this send can no
    // longer be this panel's — which is exactly the state the catch has to
    // clean up after. Typing first, so `disabled` is answering the fence and
    // not merely an empty composer.
    await jumpTo(view, OTHER_PROJECT_ID);
    await type("B작품 요청");
    expect((screen.getByTestId("agent-send") as HTMLButtonElement).disabled).toBe(true);

    await act(async () => {
      pending.reject({ data: { reason: "provider_unreachable" } });
    });

    expect((screen.getByTestId("agent-send") as HTMLButtonElement).disabled).toBe(false);
    // And the affordance has to be telling the truth: the press goes out.
    await pressEnter();
    expect(rpc.agentRun).toHaveBeenCalledTimes(2);
    expect(rpc.agentRun).toHaveBeenLastCalledWith(OTHER_PROJECT_ID, "B작품 요청", NODE_ID, undefined);
    // The refused send for the work the writer left is still not news here.
    expect(screen.getByTestId("agent-log").textContent).not.toContain("A작품 요청");
  });
});

// A passage the writer highlighted and sent from the editor's selection menu
// rides along with their next message, as one of its `selections`.
describe("AgentPanel selected passage", () => {
  type Request = { id: number; text: string; nodeId: string };

  function panelWith(request: Request | null, nodeId = NODE_ID) {
    return (
      <MemoryRouter>
        <AgentPanel onClose={vi.fn()} projectId={PROJECT_ID} nodeId={nodeId} selectionRequest={request} />
      </MemoryRouter>
    );
  }

  async function renderWith(request: Request | null) {
    rpc.providersList.mockImplementation(() =>
      Promise.resolve([row({ configured: true, consented: true })]),
    );
    const view = render(panelWith(request));
    await screen.findByTestId("agent-log");
    return view;
  }

  const passage = { id: 1, text: "소매 끝에는 볼펜 자국이 잔뜩 묻어 있었다.", nodeId: NODE_ID };

  it("attaches the passage above the composer and sends it with the next message", async () => {
    rpc.agentRun.mockImplementation(() => Promise.resolve({ run_id: "r1" }));
    await renderWith(passage);

    expect(screen.getByTestId("agent-attachment").textContent).toContain(passage.text);
    await type("이 문장 자연스러워?");
    await pressEnter();

    expect(rpc.agentRun).toHaveBeenCalledWith(PROJECT_ID, "이 문장 자연스러워?", NODE_ID, [{ node_id: NODE_ID, text: passage.text }]);
    expect(screen.queryByTestId("agent-attachment")).toBeNull();
    expect(screen.getByTestId("agent-user-selection").textContent).toBe(passage.text);
  });

  it("sends nothing extra once the writer removes the passage", async () => {
    rpc.agentRun.mockImplementation(() => Promise.resolve({ run_id: "r1" }));
    await renderWith(passage);

    await act(async () => {
      screen.getByTestId("agent-attachment-remove").click();
    });
    await type("안녕");
    await pressEnter();

    expect(rpc.agentRun.mock.calls[0][3]).toBeUndefined();
  });

  const second = { id: 2, text: "새로 고른 문단", nodeId: "node-2" };
  const selections = [{ node_id: NODE_ID, text: passage.text }, { node_id: "node-2", text: second.text }];

  async function renderWithTwo() {
    const view = await renderWith(passage);
    await act(async () => {
      view.rerender(panelWith(second, "node-2"));
    });
    return view;
  }

  it("collects passages, across scenes, and sends them all with one message", async () => {
    rpc.agentRun.mockImplementation(() => Promise.resolve({ run_id: "r1" }));
    await renderWithTwo();
    expect(screen.getAllByTestId("agent-attachment")).toHaveLength(2);

    await type("둘을 비교해 줘");
    await pressEnter();

    expect(rpc.agentRun).toHaveBeenCalledWith(PROJECT_ID, "둘을 비교해 줘", "node-2", selections);
    expect(screen.queryByTestId("agent-attachment")).toBeNull();
    expect(screen.getAllByTestId("agent-user-selection").map((q) => q.textContent)).toEqual([passage.text, second.text]);
  });

  it("keeps unsent passages while the panel is closed, but not a removed one", async () => {
    const held = { current: [] };
    const open = (request: Request | null) => (
      <MemoryRouter>
        <AgentPanel onClose={vi.fn()} projectId={PROJECT_ID} nodeId={NODE_ID} selectionRequest={request} heldPassagesRef={held} />
      </MemoryRouter>
    );
    rpc.providersList.mockImplementation(() => Promise.resolve([row({ configured: true, consented: true })]));
    render(open(passage)).unmount();
    const view = render(open(second));
    expect(await screen.findAllByTestId("agent-attachment")).toHaveLength(2);
    await act(async () => {
      screen.getAllByTestId("agent-attachment-remove")[0].click();
    });
    view.unmount();
    render(open(null));
    expect((await screen.findAllByTestId("agent-attachment")).map((a) => a.textContent)).toEqual([second.text]);
  });

  it("removes only the passage whose button is pressed, and never holds the same one twice", async () => {
    const view = await renderWithTwo();
    await act(async () => {
      view.rerender(panelWith({ ...second, id: 3 }, "node-2"));
    });
    expect(screen.getAllByTestId("agent-attachment")).toHaveLength(2);
    await act(async () => {
      screen.getAllByTestId("agent-attachment-remove")[0].click();
    });
    expect(screen.getAllByTestId("agent-attachment").map((a) => a.textContent)).toEqual([second.text]);
  });

  describe("while a turn runs", () => {
    async function busyWithTwo(queued = true) {
      rpc.agentRun.mockImplementation(() => Promise.resolve({ run_id: "r1" }));
      rpc.agentSteer.mockImplementation(() => Promise.resolve({ run_id: "r1", queued }));
      const view = await renderWith(null);
      await type("써줘");
      await pressEnter();
      for (const request of [passage, second]) {
        await act(async () => {
          view.rerender(panelWith(request));
        });
      }
      return view;
    }

    it("queues the passages with the message and draws them as quotes once delivered", async () => {
      await busyWithTwo();
      await type("이거야");
      await pressEnter();

      const [, steerId, prompt, sent] = rpc.agentSteer.mock.calls[0];
      expect(prompt).toBe("이거야");
      expect(sent).toEqual(selections);
      expect(screen.queryByTestId("agent-attachment")).toBeNull();
      expect(screen.getAllByTestId("agent-queued-quote").map((q) => q.textContent)).toEqual([passage.text, second.text]);

      await emit("agent-steered", {
        run_id: "r1",
        seq: 5,
        steer_id: steerId,
        text: `<selection node_id="${NODE_ID}">\n${passage.text}\n</selection>\n\n<selection node_id="node-2">\n${second.text}\n</selection>\n\n이거야`,
      });
      expect(screen.queryByTestId("agent-queued-item")).toBeNull();
      expect(screen.getAllByTestId("agent-user-selection").map((q) => q.textContent)).toEqual([passage.text, second.text]);
      const bubbles = screen.getByTestId("agent-log").querySelectorAll(".msg.user .msg-bubble");
      expect(bubbles[bubbles.length - 1].textContent).toBe("이거야");
    });

    it("sends queued passages with their own message when the engine did not take it", async () => {
      const view = await busyWithTwo(false);
      await type("이거야");
      await pressEnter();
      await type("짧게");
      await pressEnter();
      await act(async () => {
        view.rerender(panelWith({ id: 3, text: "셋째 문단", nodeId: NODE_ID }));
      });
      await type("이것도");
      await pressEnter();

      rpc.agentRun.mockImplementation(() => Promise.resolve({ run_id: "r2" }));
      await emit("agent-done", { run_id: "r1", usage: { input: 1, output: 1 } });
      expect(rpc.agentRun).toHaveBeenLastCalledWith(PROJECT_ID, "이거야\n\n짧게", NODE_ID, selections);
      expect(screen.getAllByTestId("agent-queued-item")).toHaveLength(1);

      rpc.agentRun.mockImplementation(() => Promise.resolve({ run_id: "r3" }));
      await emit("agent-done", { run_id: "r2", usage: { input: 1, output: 1 } });
      expect(rpc.agentRun).toHaveBeenLastCalledWith(PROJECT_ID, "이것도", NODE_ID, [{ node_id: NODE_ID, text: "셋째 문단" }]);
      expect(screen.queryByTestId("agent-queued-item")).toBeNull();
    });

    it("puts queued passages back above the composer when the turn is cancelled", async () => {
      await busyWithTwo();
      await type("이거야");
      await pressEnter();
      await emit("agent-cancelled", { run_id: "r1" });
      expect(composer().value).toBe("이거야");
      expect(screen.getAllByTestId("agent-attachment")).toHaveLength(2);
    });
  });

  it("drops the passages when another work opens", async () => {
    const view = await renderWith(passage);
    await act(async () => {
      view.rerender(
        <MemoryRouter>
          <AgentPanel onClose={vi.fn()} projectId="other" nodeId="node-9" selectionRequest={passage} />
        </MemoryRouter>,
      );
    });
    expect(screen.queryByTestId("agent-attachment")).toBeNull();
  });

  it("hands the passage back when the send is refused", async () => {
    rpc.agentRun.mockImplementation(() => Promise.reject(new Error("busy")));
    await renderWith(passage);
    await type("다듬어 줘");
    await pressEnter();
    expect(screen.getByTestId("agent-attachment").textContent).toContain(passage.text);
  });

  it("offers passage starters that fill the composer without sending", async () => {
    await renderWith(passage);
    await act(async () => {
      screen.getByTestId("agent-selection-starter-polish").click();
    });
    expect(composer().value).toBe("agentPanel.selectionStarters.polish.prompt");
    expect(rpc.agentRun).not.toHaveBeenCalled();
  });

  it("restores a sent passage as a quote, apart from the writer's words", async () => {
    rpc.agentHistory.mockImplementation(() =>
      Promise.resolve([historyRow({ content: "<selection>\n첫 줄\n둘째 줄\n</selection>\n\n줄여 줘" })]),
    );
    await renderWith(null);
    expect(screen.getByTestId("agent-user-selection").textContent).toBe("첫 줄\n둘째 줄");
    expect(screen.getByTestId("agent-log").querySelector(".msg.user .msg-bubble")?.textContent).toBe("줄여 줘");
  });

  it("leaves a message that merely mentions the tag alone", () => {
    expect(splitSelections("<selection> 태그가 뭐야?")).toEqual({ text: "<selection> 태그가 뭐야?" });
  });
});

// story-assist Phase 4: the forecast sheet's [개요 반영 제안 요청] button fills
// the composer from outside through externalDraft/externalDraftNonce. The
// panel unmounts on close, so it cannot remember which nonce it already
// applied — onExternalDraftApplied is how the caller (Workspace.tsx) learns
// to clear its own request, or the same stale request would come back and
// overwrite a fresh draft the next time the writer opens the panel.
describe("AgentPanel external draft (story-assist Phase 4)", () => {
  function panelWith(
    externalDraft: string | undefined,
    externalDraftNonce: number | undefined,
    onExternalDraftApplied: (() => void) | undefined,
    initialDraft?: string,
  ) {
    return (
      <MemoryRouter>
        <AgentPanel
          onClose={vi.fn()}
          projectId={PROJECT_ID}
          nodeId={NODE_ID}
          initialDraft={initialDraft}
          externalDraft={externalDraft}
          externalDraftNonce={externalDraftNonce}
          onExternalDraftApplied={onExternalDraftApplied}
        />
      </MemoryRouter>
    );
  }

  async function renderWith(
    externalDraft: string | undefined,
    externalDraftNonce: number | undefined,
    onExternalDraftApplied: (() => void) | undefined,
    initialDraft?: string,
  ) {
    rpc.providersList.mockImplementation(() =>
      Promise.resolve([row({ configured: true, consented: true })]),
    );
    const view = render(panelWith(externalDraft, externalDraftNonce, onExternalDraftApplied, initialDraft));
    await screen.findByTestId("agent-log");
    return view;
  }

  it("fills the composer from the external draft and tells the caller it was applied", async () => {
    const applied = vi.fn();
    await renderWith("개요 반영 제안 요청 문구", 1, applied);
    expect(composer().value).toBe("개요 반영 제안 요청 문구");
    expect(applied).toHaveBeenCalledTimes(1);
  });

  // The regression itself (#231 fix round): closing the panel unmounts it,
  // and reopening it used to rerun the external-draft effect on mount with
  // the same old nonce, stomping whatever initialDraft (or draft the writer
  // had started typing) the fresh mount should have shown instead. The fix
  // is Workspace.tsx clearing its request once onExternalDraftApplied fires
  // above — modelled here by the second mount simply not receiving the
  // external draft props anymore, the way a cleared caller would render it.
  it("does not reapply a stale external draft after the caller clears it and the panel reopens", async () => {
    const applied = vi.fn();
    const view = await renderWith("개요 반영 제안 요청 문구", 1, applied);
    expect(composer().value).toBe("개요 반영 제안 요청 문구");

    // Close (unmount) the panel — AgentPanel carries no state across this.
    view.unmount();

    // Reopen: the caller honoured onExternalDraftApplied and cleared its
    // request, so this mount gets no external draft at all — only whatever
    // fresh initialDraft applies to a new open (here, the writer's own
    // in-progress draft from the Library import flow).
    await renderWith(undefined, undefined, undefined, "작가가 쓰던 초안");
    expect(composer().value).toBe("작가가 쓰던 초안");
  });
});

describe("AgentPanel attached images", () => {
  beforeEach(() => {
    rpc.agentHistory.mockImplementation(() => Promise.resolve([]));
    rpc.settingsGet.mockImplementation(() => Promise.resolve({ review_tools_enabled: true }));
  });

  async function pick(...files: File[]) {
    await act(async () => {
      fireEvent.change(screen.getByTestId("agent-image-input"), { target: { files } });
    });
  }

  const png = (name: string) => new File(["abc"], name, { type: "image/png" });

  it("sends picked pictures with the message and shows them above it", async () => {
    rpc.agentRun.mockImplementation(() => Promise.resolve({ run_id: "r1" }));
    await renderReady();

    await pick(png("a.png"), png("b.png"));
    expect(await screen.findByTestId("agent-images")).toBeTruthy();
    expect(screen.getByTestId("agent-images").querySelectorAll("img")).toHaveLength(2);
    await act(async () => {
      fireEvent.click(screen.getByTestId("agent-image-remove-1"));
    });
    await type("이 얼굴로 인물 시트 채워줘");
    await pressEnter();

    expect(rpc.agentRun).toHaveBeenCalledWith(PROJECT_ID, "이 얼굴로 인물 시트 채워줘", NODE_ID, undefined, [
      { mime: "image/png", data_base64: "YWJj" },
    ]);
    expect(screen.queryByTestId("agent-images")).toBeNull();
    expect(screen.getByTestId("agent-user-images").querySelectorAll("img")).toHaveLength(1);
  });

  it("refuses what the engine would refuse, before sending", async () => {
    await renderReady();
    await pick(new File(["x"], "a.svg", { type: "image/svg+xml" }));
    expect(screen.queryByTestId("agent-images")).toBeNull();
    await pick(png("1.png"), png("2.png"), png("3.png"), png("4.png"), png("5.png"));
    expect((await screen.findByTestId("agent-images")).querySelectorAll("img")).toHaveLength(4);
    expect(screen.getByTestId("agent-attach-image")).toBeDisabled();
  });

  it("gives the pictures back when the send is refused", async () => {
    rpc.agentRun.mockImplementation(() => Promise.reject({ code: -32000, message: "x", data: { reason: "agent_attachment_unsupported" } }));
    await renderReady();
    await pick(png("a.png"));
    await screen.findByTestId("agent-images");
    await type("봐 줘");
    await pressEnter();
    expect(screen.getByTestId("agent-images").querySelectorAll("img")).toHaveLength(1);
  });

  it("restores a message that had pictures with their count", async () => {
    rpc.agentHistory.mockImplementation(() =>
      Promise.resolve([historyRow({ content: '얼굴 참고해 줘\n\n<images count="2"/>' })]),
    );
    await renderReady();
    expect(await screen.findByTestId("agent-user-image-count")).toBeTruthy();
    expect(screen.getByTestId("agent-log").querySelector(".msg.user .msg-bubble")?.textContent).toBe("얼굴 참고해 줘");
    expect(splitImages("<images count=\"2\"/> 이게 뭐야?")).toEqual({ text: "<images count=\"2\"/> 이게 뭐야?" });
  });
});

describe("AgentPanel — the agent's question card", () => {
  const ask = {
    questions: [
      { header: "연도", question: "누가 쓰러뜨렸나요?", options: [{ label: "백가 선대" }, { label: "묵로 본인" }] },
    ],
  };
  const historyRow = (id: string, role: string, content: string): AgentHistoryRow => ({
    id,
    project_id: PROJECT_ID,
    run_id: "run-1",
    role,
    status: "done",
    content,
    created_at: 0,
  });

  beforeEach(() => {
    vi.clearAllMocks();
    ev.listeners.clear();
    rpc.agentHistory.mockResolvedValue([]);
    rpc.providersList.mockResolvedValue([row({ configured: true, consented: true })]);
    rpc.settingsGet.mockResolvedValue({});
    rpc.agentRun.mockResolvedValue({ run_id: "run-2" });
  });

  async function emitCard() {
    renderPanel();
    await screen.findByTestId("agent-composer");
    await emit("agent-tool", { run_id: "run-1", project_id: PROJECT_ID, name: "linetta_ask_writer", state: "started" });
    await emit("agent-tool", { run_id: "run-1", project_id: PROJECT_ID, name: "linetta_ask_writer", state: "done", ask });
    await emit("agent-done", { run_id: "run-1", project_id: PROJECT_ID, usage: { input: 1, output: 1 } });
  }

  it("draws the card in place of the tool line and sends the answers as a turn", async () => {
    await emitCard();
    expect(await screen.findByTestId("agent-ask")).toBeInTheDocument();
    expect(screen.queryByTestId("tool-line")).toBeNull();
    // The card is what there is to do next; the follow-up chips would only
    // take room from it.
    expect(screen.queryByTestId("agent-followups")).toBeNull();

    fireEvent.change(screen.getByTestId("agent-composer"), { target: { value: "쓰던 문장" } });
    fireEvent.click(screen.getByLabelText("백가 선대"));
    fireEvent.click(screen.getByTestId("agent-ask-submit"));

    expect(rpc.agentRun).toHaveBeenCalledWith(PROJECT_ID, "연도: 백가 선대", NODE_ID, undefined);
    // What the writer was typing is not theirs to lose to a card.
    expect(screen.getByTestId("agent-composer")).toHaveValue("쓰던 문장");
    expect(await screen.findByTestId("agent-ask-closed")).toBeInTheDocument();
  });

  it("keeps the card open when the send is refused", async () => {
    rpc.agentRun.mockRejectedValueOnce({ data: { reason: "agent_busy" } });
    await emitCard();
    fireEvent.click(await screen.findByLabelText("백가 선대"));
    fireEvent.click(screen.getByTestId("agent-ask-submit"));

    expect(await screen.findByTestId("agent-send-error")).toBeInTheDocument();
    expect(screen.getByTestId("agent-ask")).toBeInTheDocument();
    expect(screen.getByTestId("agent-composer")).toHaveValue("");
  });

  it("restores an unanswered card, and folds one the writer has answered", async () => {
    const card = JSON.stringify({ name: "linetta_ask_writer", ok: true, ask });
    rpc.agentHistory.mockResolvedValueOnce([historyRow("1", "user", "고쳐 줘"), historyRow("2", "tool", card)]);
    const { unmount } = renderPanel();
    expect(await screen.findByTestId("agent-ask")).toBeInTheDocument();
    unmount();

    rpc.agentHistory.mockResolvedValueOnce([
      historyRow("1", "user", "고쳐 줘"),
      historyRow("2", "tool", card),
      historyRow("3", "user", "연도: 백가 선대"),
    ]);
    renderPanel();
    expect(await screen.findByTestId("agent-ask-closed")).toBeInTheDocument();
    expect(screen.queryByTestId("agent-ask")).toBeNull();
  });
});

describe("AgentPanel starting the conversation over", () => {
  beforeEach(() => {
    rpc.agentStartFresh.mockClear();
  });

  it("offers it only once there is a conversation", async () => {
    await restoreWith();
    expect(screen.queryByTestId("agent-start-fresh")).toBeNull();
  });

  it("asks first, then opens an empty conversation", async () => {
    await restoreWith(historyRow({ role: "user", content: "안녕" }));
    fireEvent.click(await screen.findByTestId("agent-start-fresh"));
    expect(rpc.agentStartFresh).not.toHaveBeenCalled();
    rpc.agentHistory.mockImplementation(() => Promise.resolve([]));
    fireEvent.click(screen.getByTestId("agent-start-fresh-go"));
    await waitFor(() => expect(rpc.agentStartFresh).toHaveBeenCalledWith(PROJECT_ID));
    await waitFor(() => expect(screen.queryByText("안녕")).toBeNull());
    expect(screen.queryByTestId("agent-start-fresh-confirm")).toBeNull();
    // Nothing to start over from any more, and nothing to say about it.
    expect(screen.queryByTestId("agent-start-fresh")).toBeNull();
    expect(screen.queryByText("agentPanel.historyCut")).toBeNull();
  });

  it("keeps the log when the engine refuses", async () => {
    await restoreWith(historyRow({ role: "user", content: "안녕" }));
    rpc.agentStartFresh.mockRejectedValueOnce(new Error("no"));
    fireEvent.click(await screen.findByTestId("agent-start-fresh"));
    fireEvent.click(screen.getByTestId("agent-start-fresh-go"));
    await waitFor(() => expect(rpc.agentStartFresh).toHaveBeenCalled());
    expect(screen.getByText("안녕")).toBeTruthy();
    await waitFor(() => expect((screen.getByTestId("agent-start-fresh") as HTMLButtonElement).disabled).toBe(false));
  });

  it("fills the composer from the long-form tools and sends nothing itself", async () => {
    await restoreWith(historyRow({ role: "user", content: "안녕" }));
    fireEvent.click(await screen.findByTestId("agent-longform"));
    fireEvent.click(screen.getByTestId("agent-longform-close_arc"));
    expect(rpc.agentRun).not.toHaveBeenCalled();
    expect((screen.getByLabelText("agentPanel.composer.label") as HTMLTextAreaElement).value)
      .toBe("close arc text");
  });

  it("has no long-form button when the engine lists no long-form prompts", async () => {
    rpc.agentPrompts.mockResolvedValue({ prompts: PROMPTS.filter((p) => !p.slots.includes("longform")) });
    await restoreWith(historyRow({ role: "user", content: "안녕" }));
    await screen.findByTestId("agent-start-fresh");
    expect(screen.queryByTestId("agent-longform")).toBeNull();
  });

  it("can fill the composer to move decisions to the ledger first", async () => {
    await restoreWith(historyRow({ role: "user", content: "안녕" }));
    fireEvent.click(await screen.findByTestId("agent-start-fresh"));
    fireEvent.click(screen.getByTestId("agent-start-fresh-tidy"));
    expect(rpc.agentStartFresh).not.toHaveBeenCalled();
    expect((screen.getByLabelText("agentPanel.composer.label") as HTMLTextAreaElement).value)
      .toBe("agentPanel.startFresh.tidyPrompt");
  });
});

describe("AgentPanel conversation list", () => {
  const LIST = [
    { id: "c2", title: "둘째 물음", excerpt: "둘째 답", started_at: 3, updated_at: 4, open: true },
    { id: "", title: "첫 물음", started_at: 1, updated_at: 2 },
  ];

  beforeEach(() => {
    rpc.agentConversations.mockReset().mockResolvedValue(LIST);
    rpc.agentOpenConversation.mockReset().mockResolvedValue({ ok: true });
    rpc.agentDeleteConversation.mockReset().mockResolvedValue({ ok: true });
  });

  async function openList() {
    fireEvent.click(await screen.findByTestId("agent-conversations-toggle"));
    return screen.findAllByTestId("agent-conversation");
  }

  it("reopens an earlier conversation in place of the one on screen", async () => {
    await restoreWith(historyRow({ role: "user", content: "둘째 물음 전문" }));
    const rows = await openList();
    expect(rows[0].getAttribute("aria-current")).toBe("true");
    rpc.agentHistory.mockImplementation(() =>
      Promise.resolve([historyRow({ role: "user", content: "첫 물음 전문" }), historyRow({ role: "assistant", content: "첫 답 전문" })]));
    fireEvent.click(rows[1]);
    expect(await screen.findByText("첫 물음 전문")).toBeTruthy();
    // "" is the first conversation's id, not a missing one.
    expect(rpc.agentOpenConversation).toHaveBeenCalledWith(PROJECT_ID, "");
    expect(screen.queryByText("둘째 물음 전문")).toBeNull();
    expect(screen.queryByTestId("agent-conversations")).toBeNull();
  });

  it("drops what a finished turn of the conversation it left still sends", async () => {
    await restoreWith(historyRow({ role: "user", content: "둘째" }));
    await emit("agent-delta", { run_id: "r-old", project_id: PROJECT_ID, text: "답" });
    await emit("agent-done", { run_id: "r-old", project_id: PROJECT_ID });
    const rows = await openList();
    rpc.agentHistory.mockImplementation(() => Promise.resolve([historyRow({ role: "user", content: "첫 물음 전문" })]));
    fireEvent.click(rows[1]);
    await screen.findByText("첫 물음 전문");
    await emit("agent-delta", { run_id: "r-old", project_id: PROJECT_ID, text: "뒤늦은 글" });
    expect(screen.getByTestId("agent-log").textContent).not.toContain("뒤늦은 글");
  });

  it("deletes only after asking, and leaves the log alone for another conversation", async () => {
    await restoreWith(historyRow({ role: "user", content: "둘째 물음 전문" }));
    await openList();
    fireEvent.click(screen.getAllByTestId("agent-conversation-delete")[1]);
    expect(rpc.agentDeleteConversation).not.toHaveBeenCalled();
    rpc.agentConversations.mockResolvedValue(LIST.slice(0, 1));
    fireEvent.click(screen.getByTestId("agent-conversation-delete-go"));
    await waitFor(() => expect(rpc.agentDeleteConversation).toHaveBeenCalledWith(PROJECT_ID, ""));
    await waitFor(() => expect(screen.getAllByTestId("agent-conversation")).toHaveLength(1));
    expect(screen.getByText("둘째 물음 전문")).toBeTruthy();
  });

  it("empties the log when the conversation on screen is deleted", async () => {
    await restoreWith(historyRow({ role: "user", content: "둘째 물음 전문" }));
    await openList();
    fireEvent.click(screen.getAllByTestId("agent-conversation-delete")[0]);
    rpc.agentHistory.mockImplementation(() => Promise.resolve([]));
    fireEvent.click(screen.getByTestId("agent-conversation-delete-go"));
    await waitFor(() => expect(screen.queryByText("둘째 물음 전문")).toBeNull());
    expect(rpc.agentDeleteConversation).toHaveBeenCalledWith(PROJECT_ID, "c2");
  });

  it("cannot leave a conversation while a turn is writing to it", async () => {
    await restoreWith(historyRow({ role: "user", content: "둘째" }));
    rpc.agentRun.mockResolvedValue({ run_id: "r-live" });
    fireEvent.change(screen.getByLabelText("agentPanel.composer.label"), { target: { value: "써 줘" } });
    fireEvent.click(screen.getByLabelText("agentPanel.composer.send"));
    await screen.findByText("써 줘");
    for (const row of await openList()) expect((row as HTMLButtonElement).disabled).toBe(true);
  });

  it("reads further back on request, above what is already there", async () => {
    const all = Array.from({ length: 320 }, (_, i) => historyRow({ id: `m${i}`, role: "user", content: `말 ${i}` }));
    await restoreWith(...all.slice(20));
    await screen.findByText("말 20");
    rpc.agentHistory.mockImplementation(() => Promise.resolve(all));
    fireEvent.click(screen.getByTestId("agent-earlier"));
    await screen.findByText("말 0");
    expect(screen.getByTestId("agent-log").querySelectorAll(".msg.user")).toHaveLength(320);
    expect(screen.queryByTestId("agent-earlier")).toBeNull();
  });
});

describe("AgentPanel on the Linetta trial", () => {
  const trial = (remaining: number) => ({
    state: "available",
    granted_tokens: 3_000_000,
    used_tokens: 3_000_000 - remaining,
    remaining_tokens: remaining,
  });

  beforeEach(() => {
    vi.clearAllMocks();
    ev.listeners.clear();
    rpc.agentHistory.mockImplementation(() => Promise.resolve([]));
    rpc.agentPrompts.mockImplementation(() => Promise.resolve({ prompts: [] }));
    rpc.settingsGet.mockImplementation(() => Promise.resolve({ review_tools_enabled: true }));
    rpc.proposalsList.mockImplementation(() => Promise.resolve([]));
  });

  async function renderOnTrial() {
    rpc.providersList.mockImplementation(() =>
      Promise.resolve([row({ id: "linetta-trial", auth: "works", configured: true, consented: true })]),
    );
    renderPanel();
    await screen.findByTestId("agent-log");
  }

  it("shows the remaining tokens in the header and reads them again after each turn", async () => {
    rpc.trialStatus.mockResolvedValueOnce(trial(2_134_000)).mockResolvedValueOnce(trial(400_000));
    await renderOnTrial();
    const chip = await screen.findByTestId("agent-trial-remaining");
    expect(chip.textContent).toBe("agentPanel.trial.remaining:amount=2.1");
    expect(chip.className).not.toContain("is-low");

    await emit("agent-done", { run_id: "r1" });
    await waitFor(() =>
      expect(screen.getByTestId("agent-trial-remaining").textContent).toBe("agentPanel.trial.remaining:amount=0.4"),
    );
    expect(screen.getByTestId("agent-trial-remaining").className).toContain("is-low");
    expect(rpc.trialStatus).toHaveBeenCalledTimes(2);
  });

  it.each([
    ["provider_trial_exhausted", "errors.providerTrialExhausted"],
    ["provider_trial_paused", "errors.providerTrialPaused"],
  ])("%s ends the turn with a way to connect the writer's own key", async (reason, text) => {
    rpc.trialStatus.mockResolvedValue(trial(0));
    await renderOnTrial();
    await emit("agent-error", { run_id: "r1", reason, message: "429" });
    const notice = notices()[0];
    expect(notice.textContent).toBe(`${text} agentPanel.trial.connectOwnKey`);
    expect(notice.querySelector("a")?.getAttribute("href")).toBe("/settings");
  });

  it("reads provider_auth_failed on the trial as a lost Works connection", async () => {
    rpc.trialStatus.mockResolvedValue(trial(1_000_000));
    await renderOnTrial();
    await emit("agent-error", { run_id: "r1", reason: "provider_auth_failed", message: "401" });
    expect(notices()[0].textContent).toBe("agentPanel.trial.authFailed agentPanel.trial.reconnect");
  });

  it("asks nothing about the trial on another provider", async () => {
    await renderReady();
    expect(screen.queryByTestId("agent-trial-remaining")).toBeNull();
    expect(rpc.trialStatus).not.toHaveBeenCalled();
  });
});

describe("turnChanges", () => {
  const tool = (id: string, over: object) =>
    ({ kind: "tool", id, name: "linetta_revise_scene", summary: "", state: "ok", ...over }) as never;
  const user = (id: string) => ({ kind: "user", id, text: "고쳐줘" }) as never;
  const bot = (id: string) => ({ kind: "assistant", id, text: "고쳤어요" }) as never;

  it("compares each scene with its text from before the turn's first write to it", () => {
    const got = turnChanges([
      user("u1"),
      tool("t1", { snapshotIds: { a: "a1" } }),
      tool("t2", { snapshotIds: { a: "a2", b: "b1" } }),
      tool("t3", { state: "error", snapshotIds: { c: "c1" } }),
      bot("r1"),
      user("u2"),
      bot("r2"),
    ]);
    expect([...got]).toEqual([["r1", [{ nodeId: "a", snapshotId: "a1" }, { nodeId: "b", snapshotId: "b1" }]]]);
  });

  it("goes under the last write of a turn cut short, and reads an older conversation's write", () => {
    const got = turnChanges([
      user("u1"),
      tool("t1", { name: "linetta_write_scene", snapshotId: "a1", nodeIds: ["a"] }),
      tool("t2", { name: "linetta_create_checkpoint", snapshotId: "x1", nodeIds: ["x"] }),
    ]);
    expect([...got]).toEqual([["t1", [{ nodeId: "a", snapshotId: "a1" }]]]);
  });
});

describe("turnReviewScenes", () => {
  const tool = (id: string, name: string, nodeIds?: string[], state: "ok" | "error" = "ok") =>
    ({ kind: "tool", id, name, summary: "", state, nodeIds }) as never;
  const user = (id: string) => ({ kind: "user", id, text: "써줘" }) as never;
  const bot = (id: string) => ({ kind: "assistant", id, text: "다 썼어요" }) as never;

  it("names the scenes a turn wrote or revised under that turn's last reply, once each", () => {
    const got = turnReviewScenes([
      user("u1"),
      tool("t1", "linetta_write_scene", ["a"]),
      tool("t2", "linetta_revise_scene", ["a", "b"]),
      tool("t3", "linetta_read_scene", ["c"]),
      tool("t4", "linetta_write_scene", ["d"], "error"),
      bot("r1"),
      user("u2"),
      bot("r2"),
    ]);
    expect(got.get("r1")).toEqual(["a", "b"]);
    expect(got.has("r2")).toBe(false);
  });
});

describe("AgentPanel steering", () => {
  function botBubbles(): HTMLElement[] {
    return Array.from(screen.getByTestId("agent-log").querySelectorAll<HTMLElement>(".msg.bot .msg-bubble"));
  }
  function userBubbles(): HTMLElement[] {
    return Array.from(screen.getByTestId("agent-log").querySelectorAll<HTMLElement>(".msg.user .msg-bubble"));
  }
  async function busyTurn() {
    rpc.agentRun.mockImplementation(() => Promise.resolve({ run_id: "r1" }));
    rpc.agentSteer.mockImplementation(() => Promise.resolve({ run_id: "r1", queued: true }));
    await renderReady();
    await type("써줘");
    await pressEnter();
  }

  it("queues a message typed while busy through agent.steer, and swaps stop for send only when there is text", async () => {
    await busyTurn();
    expect(screen.getByTestId("agent-stop")).toBeTruthy();

    await type("주인공을 여자로 바꿔줘");
    expect(screen.queryByTestId("agent-stop")).toBeNull();
    expect(screen.getByTestId("agent-send")).toBeTruthy();
    await pressEnter();

    expect(rpc.agentRun).toHaveBeenCalledTimes(1);
    expect(rpc.agentSteer).toHaveBeenCalledTimes(1);
    const [projectId, steerId, prompt] = rpc.agentSteer.mock.calls[0];
    expect(projectId).toBe(PROJECT_ID);
    expect(steerId).toBeTruthy();
    expect(prompt).toBe("주인공을 여자로 바꿔줘");
    expect(composer().value).toBe("");
    expect(screen.getAllByTestId("agent-queued-item")[0].textContent).toContain("주인공을 여자로 바꿔줘");
    expect(screen.getByTestId("agent-stop")).toBeTruthy();
  });

  it("moves a steer from the queue into the log and starts a new bubble for the answer", async () => {
    await busyTurn();
    await emit("agent-delta", { run_id: "r1", text: "앞부분" });
    await type("방향 바꿔");
    await pressEnter();
    const steerId = rpc.agentSteer.mock.calls[0][1];

    await emit("agent-steered", { run_id: "r1", seq: 5, steer_id: steerId, text: "방향 바꿔" });
    expect(screen.queryByTestId("agent-queued-item")).toBeNull();
    await emit("agent-delta", { run_id: "r1", text: "뒷부분" });

    await waitFor(() => expect(botBubbles().map((b) => b.textContent)).toEqual(["앞부분", "뒷부분"]));
    expect(userBubbles().map((b) => b.textContent)).toEqual(["써줘", "방향 바꿔"]);
    const log = screen.getByTestId("agent-log");
    const order = Array.from(log.querySelectorAll(".msg")).map((m) => m.textContent);
    expect(order.indexOf("방향 바꿔")).toBeGreaterThan(order.indexOf("앞부분"));
    expect(order.indexOf("뒷부분")).toBeGreaterThan(order.indexOf("방향 바꿔"));
  });

  it("sends a steer the engine did not take as a normal turn after the run ends", async () => {
    await busyTurn();
    rpc.agentSteer.mockImplementation(() => Promise.resolve({ run_id: "r1", queued: false }));
    rpc.agentRun.mockImplementation(() => Promise.resolve({ run_id: "r2" }));
    await type("하나");
    await pressEnter();
    await type("둘");
    await pressEnter();

    await emit("agent-done", { run_id: "r1", usage: { input: 1, output: 1 } });

    expect(rpc.agentRun).toHaveBeenCalledTimes(2);
    expect(rpc.agentRun.mock.calls[1][1]).toBe("하나\n\n둘");
    expect(screen.queryByTestId("agent-queued-item")).toBeNull();
  });

  it("puts queued messages back into the composer when the turn is cancelled", async () => {
    await busyTurn();
    await type("취소돼도 남겨줘");
    await pressEnter();
    await type("쓰던 글");

    await emit("agent-cancelled", { run_id: "r1" });

    expect(screen.queryByTestId("agent-queued-item")).toBeNull();
    expect(composer().value).toBe("쓰던 글\n\n취소돼도 남겨줘");
    expect(rpc.agentRun).toHaveBeenCalledTimes(1);
  });
});

describe("copying a message", () => {
  const writeText = vi.fn();

  beforeEach(() => {
    vi.clearAllMocks();
    ev.listeners.clear();
    writeText.mockResolvedValue(undefined);
    Object.defineProperty(navigator, "clipboard", { configurable: true, value: { writeText } });
    rpc.settingsGet.mockResolvedValue({ review_tools_enabled: true });
    rpc.providersList.mockResolvedValue([row({ configured: true, consented: true })]);
    rpc.agentHistory.mockResolvedValue([
      { id: 1, run_id: "r1", role: "user", content: "<selection>\n지문\n</selection>\n\n세계관을 정리해줘", status: "done" },
      { id: 2, run_id: "r1", role: "assistant", content: "## 작품 개요\n\n- **배경**", status: "done" },
    ]);
  });
  afterEach(() => {
    vi.unstubAllGlobals();
    Reflect.deleteProperty(navigator, "clipboard");
  });

  it("copies what the writer typed, and a reply as its markdown", async () => {
    renderPanel();
    const [user, reply] = await screen.findAllByTestId("agent-copy");

    fireEvent.click(user);
    await waitFor(() => expect(user.textContent).toBe("agentPanel.copy.copied"));
    expect(writeText).toHaveBeenLastCalledWith("세계관을 정리해줘");

    fireEvent.click(reply);
    await waitFor(() => expect(reply.textContent).toBe("agentPanel.copy.copied"));
    expect(writeText).toHaveBeenLastCalledWith("## 작품 개요\n\n- **배경**");
  });

  it("says so when the clipboard refuses", async () => {
    writeText.mockRejectedValue(new Error("denied"));
    renderPanel();
    const [user] = await screen.findAllByTestId("agent-copy");
    fireEvent.click(user);
    await waitFor(() => expect(user.textContent).toBe("agentPanel.copy.failed"));
  });

  it("offers no copy of a reply still being written", async () => {
    stubFrames();
    rpc.agentHistory.mockResolvedValue([]);
    renderPanel();
    await screen.findByTestId("agent-log");
    await emit("agent-delta", { run_id: "r2", text: "절반" });
    await flushFrames();
    expect(screen.getByText("절반")).toBeTruthy();
    expect(screen.queryByTestId("agent-copy")).toBeNull();

    await emit("agent-done", { run_id: "r2", usage: { input: 1, output: 1 } });
    fireEvent.click(await screen.findByTestId("agent-copy"));
    expect(writeText).toHaveBeenLastCalledWith("절반");
  });
});
