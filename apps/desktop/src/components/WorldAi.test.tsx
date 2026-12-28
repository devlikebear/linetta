import { act, render, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { beforeEach, describe, expect, it, vi } from "vitest";
import { I18nProvider } from "../lib/i18n";
import type { SuggestionItem, WorldEditDonePayload } from "../lib/types";
import { resetWorldAi, startWorldRun } from "../lib/worldAi";
import { WorldAiButton, WorldAiResults, WorldAiStrip } from "./WorldAi";

const events = vi.hoisted(() => ({ listeners: new Map<string, (event: { payload: unknown }) => void>() }));
vi.mock("@tauri-apps/api/event", () => ({
  listen: (name: string, listener: (event: { payload: unknown }) => void) => {
    events.listeners.set(name, listener);
    return Promise.resolve(() => events.listeners.delete(name));
  },
}));
const mocks = vi.hoisted(() => ({ worldEdit: vi.fn(), cancel: vi.fn(), list: vi.fn(), accept: vi.fn(), reject: vi.fn(), revertFields: vi.fn() }));
vi.mock("../lib/rpc", () => ({
  settings: { get: vi.fn().mockResolvedValue({ language: "ko" }) },
  agent: { worldEdit: mocks.worldEdit, cancel: mocks.cancel },
  proposals: { list: mocks.list, accept: mocks.accept, reject: mocks.reject, revertFields: mocks.revertFields },
}));

const change = (id: string, field: "role" | "summary" | "attribute", from: string, to: string, extra: Partial<SuggestionItem> = {}): SuggestionItem => ({
  id, proposal_id: "p", ordinal: 0, op_type: "update_entity",
  op: { op: "update_entity", entity_id: "e1", ...(field === "attribute" ? { attributes: { 말투: to } } : { [field]: to }) },
  before: { field, key: field === "attribute" ? "말투" : undefined, value: from, exists: from !== "" },
  summary: "", depends_on: [], blocked_by_rejected: false, evidence: [], from_node_ids: [], duplicates: [],
  status: "pending", result: {}, status_at: 1, ...extra,
});
const waiting = (...items: SuggestionItem[]) => mocks.list.mockResolvedValue({
  proposals: [{ id: "p", project_id: "w1", purpose: "world_edit", source: "agent", summary: "", created_at: 1, items }],
});
const finish = (over: Partial<WorldEditDonePayload>) => act(() => events.listeners.get("agent-world")!({
  payload: { project_id: "w1", entity_id: "e1", run_id: "r1", action: "ask", outcome: "done", item_ids: [], ...over },
}));
const show = (ui: React.ReactElement) => render(<I18nProvider>{ui}</I18nProvider>);

beforeEach(() => {
  resetWorldAi();
  events.listeners.clear();
  Object.values(mocks).forEach((m) => m.mockReset());
  mocks.worldEdit.mockResolvedValue({ started: true, run_id: "r1" });
  mocks.cancel.mockResolvedValue({ ok: true });
  mocks.list.mockResolvedValue({ proposals: [] });
});

describe("the AI strip", () => {
  it("asks, says it is reading, and says when there is nothing to change", async () => {
    show(<WorldAiStrip projectId="w1" entityId="e1" blocked={null} />);
    await userEvent.type(screen.getByLabelText("AI에게 부탁할 일"), "말투를 구체적으로{Enter}");
    expect(mocks.worldEdit).toHaveBeenCalledWith("w1", "e1", "ask", "말투를 구체적으로");
    expect(await screen.findByText("원고를 읽고 있습니다…")).toBeInTheDocument();
    finish({ note: "말투를 알 수 있는 대사가 없습니다." });
    expect(screen.getByText("제안할 변경이 없습니다.")).toBeInTheDocument();
    expect(screen.getByText("말투를 알 수 있는 대사가 없습니다.")).toBeInTheDocument();
  });

  it("stops a run, and keeps one going while the panel is away", async () => {
    const first = show(<WorldAiStrip projectId="w1" entityId="e1" blocked={null} />);
    await userEvent.click(screen.getByRole("button", { name: "원고 보고 채우기" }));
    await waitFor(() => expect(mocks.worldEdit).toHaveBeenCalledWith("w1", "e1", "fill", undefined));
    first.unmount();
    show(<WorldAiStrip projectId="w1" entityId="e1" blocked={null} />);
    await userEvent.click(screen.getByRole("button", { name: "중지" }));
    expect(mocks.cancel).toHaveBeenCalledWith("r1");
    finish({ outcome: "cancelled" });
    expect(screen.getByText("중지했습니다. 바뀐 것은 없습니다.")).toBeInTheDocument();
  });

  it("takes an end that arrives before the reply naming the run", async () => {
    let reply!: (v: unknown) => void;
    mocks.worldEdit.mockReturnValue(new Promise((r) => { reply = r; }));
    show(<WorldAiStrip projectId="w1" entityId="e1" blocked={null} />);
    let started!: Promise<void>;
    act(() => { started = startWorldRun({ projectId: "w1", entityId: "e1" }, "shorten"); });
    await waitFor(() => expect(mocks.worldEdit).toHaveBeenCalled());
    finish({ outcome: "failed" });
    await act(async () => { reply({ started: true, run_id: "r1" }); await started; });
    expect(screen.getByText("결과를 받지 못했습니다. 바뀐 것은 없습니다.")).toBeInTheDocument();
  });

  it("says why there was nothing to run", async () => {
    mocks.worldEdit.mockResolvedValue({ started: false, nothing: "not_in_manuscript" });
    show(<WorldAiStrip projectId="w1" entityId="e1" blocked={null} />);
    await userEvent.click(screen.getByRole("button", { name: "원고 보고 채우기" }));
    expect(await screen.findByText("원고에서 이 이름을 찾지 못해 채울 근거가 없습니다.")).toBeInTheDocument();
  });

  it("says why the provider refused", async () => {
    show(<WorldAiStrip projectId="w1" entityId="e1" blocked={null} />);
    await userEvent.click(screen.getByRole("button", { name: "짧게 줄이기" }));
    await screen.findByText("살펴보고 있습니다…");
    finish({ outcome: "failed", reason: "provider_auth_failed" });
    expect(screen.queryByText(/결과를 받지 못했습니다/)).toBeNull();
    expect(screen.getByText(/로그인|인증/)).toBeInTheDocument();
  });

  it("waits for the sheet to be saved", () => {
    show(<WorldAiStrip projectId="w1" entityId="e1" blocked={null} unsaved />);
    expect(screen.getByRole("button", { name: "짧게 줄이기" })).toBeDisabled();
    expect(screen.getByText(/저장하지 않은 변경이 있습니다/)).toBeInTheDocument();
  });

  it("shows the button it cannot run, and says why when pressed", () => {
    const onToggle = vi.fn();
    show(<><WorldAiButton label="AI" open blocked="off" onToggle={onToggle} /><WorldAiStrip projectId="w1" blocked="off" /></>);
    expect(screen.getByRole("button", { name: "AI" })).toHaveAttribute("aria-disabled", "true");
    expect(screen.getByText("설정에서 '점검·제안'을 켜면 쓸 수 있습니다.")).toBeInTheDocument();
    expect(screen.queryByRole("textbox")).toBeNull();
  });

  it("points the list's results to the review screen", async () => {
    const onShowResults = vi.fn();
    show(<WorldAiStrip projectId="w1" blocked={null} onShowResults={onShowResults} />);
    await userEvent.click(screen.getByRole("button", { name: "긴 요약 줄이기" }));
    await screen.findByText("살펴보고 있습니다…");
    finish({ entity_id: undefined, action: "shorten", item_ids: ["a", "b"], omitted: 3 });
    expect(screen.getByText(/제안 2개를/)).toBeInTheDocument();
    expect(screen.getByText(/다루지 못한 요소가 3개/)).toBeInTheDocument();
    await userEvent.click(screen.getByRole("button", { name: "보기" }));
    expect(onShowResults).toHaveBeenCalled();
  });
});

describe("the changes waiting on an element", () => {
  const results = (editing: string[] = [], onChanged = vi.fn()) => {
    show(<WorldAiResults projectId="w1" entityId="e1" editing={new Set(editing)} onChanged={onChanged} onOpenEvidence={vi.fn()} />);
    return onChanged;
  };

  it("shows before and after, applies only the chosen ones, and puts them back", async () => {
    waiting(change("a", "role", "", "문하생"), change("b", "summary", "긴 요약", "짧은 요약"), change("other", "role", "x", "y", { op: { op: "update_entity", entity_id: "e2", role: "y" } }));
    const onChanged = results();
    const summary = await screen.findByTestId("world-ai-b");
    expect(within(summary).getByText("긴 요약")).toBeInTheDocument();
    expect(within(summary).getByText("짧은 요약")).toBeInTheDocument();
    expect(screen.queryByTestId("world-ai-other")).toBeNull();
    await userEvent.click(within(summary).getByRole("checkbox"));

    mocks.accept.mockResolvedValue({ items: [change("a", "role", "", "문하생", { status: "accepted", result: { applied: "문하생" } })] });
    waiting(change("b", "summary", "긴 요약", "짧은 요약"));
    await userEvent.click(screen.getByRole("button", { name: "1개 반영" }));
    expect(mocks.accept).toHaveBeenCalledWith("w1", ["a"]);
    expect(await screen.findByText("1개를 반영했습니다.")).toBeInTheDocument();
    expect(onChanged).toHaveBeenCalledTimes(1);

    mocks.revertFields.mockResolvedValue({ items: [change("a", "role", "", "문하생")] });
    await userEvent.click(screen.getByRole("button", { name: "되돌리기" }));
    expect(mocks.revertFields).toHaveBeenCalledWith("w1", ["a"]);
    await waitFor(() => expect(onChanged).toHaveBeenCalledTimes(2));
    expect(screen.queryByText("1개를 반영했습니다.")).toBeNull();
  });

  it("holds back a field being edited and one that has moved", async () => {
    waiting(
      change("a", "attribute", "짧음", "반말"),
      change("b", "summary", "긴 요약", "짧은 요약", { status: "failed", result: { code: "field_changed", error: "x" } }),
    );
    results(["attribute:말투"]);
    expect(within(await screen.findByTestId("world-ai-a")).getByRole("checkbox")).toBeDisabled();
    expect(within(screen.getByTestId("world-ai-b")).getByText(/바뀌어 반영하지 않았습니다/)).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "0개 반영" })).toBeDisabled();
  });

  it("discards without touching the element", async () => {
    waiting(change("a", "role", "", "문하생"));
    mocks.reject.mockResolvedValue({ ok: true });
    const onChanged = results();
    await screen.findByTestId("world-ai-a");
    mocks.list.mockResolvedValue({ proposals: [] });
    await userEvent.click(screen.getByRole("button", { name: "버리기" }));
    expect(mocks.reject).toHaveBeenCalledWith("w1", ["a"]);
    await waitFor(() => expect(screen.queryByTestId("world-ai-a")).toBeNull());
    expect(mocks.accept).not.toHaveBeenCalled();
    expect(onChanged).not.toHaveBeenCalled();
  });
});
