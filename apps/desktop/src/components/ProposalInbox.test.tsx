import { act, cleanup, render, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { I18nProvider } from "../lib/i18n";
import { ToastProvider } from "./ToastProvider";
import { ProposalInbox } from "./ProposalInbox";
import type { SuggestionBatch, SuggestionItem } from "../lib/types";

const events = vi.hoisted(() => ({ listeners: new Map<string, (event: { payload: unknown }) => void>() }));
vi.mock("@tauri-apps/api/event", () => ({
  listen: (name: string, listener: (event: { payload: unknown }) => void) => {
    events.listeners.set(name, listener);
    return Promise.resolve(() => events.listeners.delete(name));
  },
}));

const mocks = vi.hoisted(() => ({
  list: vi.fn(),
  accept: vi.fn(),
  reject: vi.fn(),
  undo: vi.fn(),
  revertFields: vi.fn(),
  extractionProgress: vi.fn(),
  settingsGet: vi.fn(),
  dismissed: vi.fn(),
  forgetDismissed: vi.fn(),
}));

vi.mock("../lib/rpc", () => ({
  settings: { get: mocks.settingsGet },
  proposals: {
    list: mocks.list,
    accept: mocks.accept,
    reject: mocks.reject,
    undo: mocks.undo,
    revertFields: mocks.revertFields,
    pendingCount: vi.fn().mockResolvedValue({ count: 0 }),
    extractionEstimate: vi.fn(),
    extractionProgress: mocks.extractionProgress,
    dismissed: mocks.dismissed,
    forgetDismissed: mocks.forgetDismissed,
  },
}));

function item(overrides: Partial<SuggestionItem> = {}): SuggestionItem {
  return {
    id: "item-1",
    proposal_id: "p-1",
    ordinal: 0,
    op_type: "create_entity",
    op: { op: "create_entity", name: "하린", kind: "character", role: "검술 사범" },
    summary: "새 인물: 하린 — 검술 사범",
    depends_on: [],
    blocked_by_rejected: false,
    evidence: [],
    from_node_ids: [],
    duplicates: [],
    status: "pending",
    result: {},
    status_at: 1000,
    ...overrides,
  };
}

function batch(items: SuggestionItem[], overrides: Partial<SuggestionBatch> = {}): SuggestionBatch {
  return {
    id: "p-1",
    project_id: "project-1",
    purpose: "general",
    source: "agent",
    summary: "묶음",
    created_at: 1000,
    items,
    ...overrides,
  };
}

function renderInbox(props: Partial<React.ComponentProps<typeof ProposalInbox>> = {}) {
  return render(
    <ToastProvider>
      <I18nProvider>
        <ProposalInbox projectId="project-1" onClose={vi.fn()} {...props} />
      </I18nProvider>
    </ToastProvider>,
  );
}

describe("ProposalInbox", () => {
  afterEach(cleanup);

  beforeEach(() => {
    vi.clearAllMocks();
    mocks.settingsGet.mockResolvedValue({ language: "ko" });
    mocks.dismissed.mockResolvedValue({ names: [] });
    mocks.forgetDismissed.mockResolvedValue({ ok: true });
    events.listeners.clear();
  });

  it("says a short name is similar to one in the work, not the same", async () => {
    mocks.list.mockResolvedValue({
      proposals: [batch([item({
        op: { op: "create_entity", name: "민준", kind: "character" },
        summary: "새 인물: 민준",
        duplicates: [{ entity_id: "e1", name: "강민준", kind: "character", matched: "partial" }],
      })])],
    });
    renderInbox();
    expect(await screen.findByText("비슷한 이름: 강민준(인물)")).toBeInTheDocument();
    expect(screen.getByRole("button", { name: /강민준/ })).toBeInTheDocument();
  });

  it("shows a field change before and after, and puts it back", async () => {
    const field = item({
      op_type: "update_entity", op: { op: "update_entity", entity_id: "e1", summary: "짧은 요약" },
      before: { field: "summary", value: "긴 요약", exists: true }, target_name: "청운관", target_kind: "place",
    });
    mocks.list.mockResolvedValue({ proposals: [batch([field], { purpose: "world_edit", summary: "" })] });
    renderInbox();
    expect(await screen.findByText("청운관 · 요약")).toBeInTheDocument();
    expect(screen.getByText("장소")).toBeInTheDocument();
    expect(screen.getByText("긴 요약")).toBeInTheDocument();
    expect(screen.getByText("짧은 요약")).toBeInTheDocument();
    mocks.accept.mockResolvedValue({ items: [{ ...field, status: "accepted", result: { applied: "짧은 요약" } }] });
    await userEvent.click(screen.getByRole("checkbox"));
    await userEvent.click(screen.getByRole("button", { name: "선택 항목 적용" }));
    mocks.revertFields.mockResolvedValue({ items: [field] });
    await userEvent.click(await screen.findByRole("button", { name: "되돌리기" }));
    expect(mocks.revertFields).toHaveBeenCalledWith("project-1", ["item-1"]);
  });

  it("lists the names turned down, even with an empty inbox, and lets one back in", async () => {
    mocks.list.mockResolvedValue({ proposals: [] });
    mocks.dismissed.mockResolvedValue({ names: [{ kind: "character", name: "김민호", dismissed_at: 1 }] });
    renderInbox();
    const list = await screen.findByTestId("proposal-dismissed");
    expect(list.textContent).toContain("다시 제안하지 않을 이름 1개");
    expect(list.textContent).toContain("김민호");
    await userEvent.click(screen.getByRole("button", { name: "다시 허용" }));
    expect(mocks.forgetDismissed).toHaveBeenCalledWith("project-1", "character", "김민호");
    await waitFor(() => expect(screen.queryByTestId("proposal-dismissed")).toBeNull());
  });

  it("groups a proposed ledger change under the ledger, with its quotes, and names a tidy-up batch", async () => {
    const onOpenNode = vi.fn();
    mocks.list.mockResolvedValue({
      proposals: [
        batch(
          [
            item({
              id: "led-1",
              op_type: "ledger_entry",
              op: { op: "" as never },
              ledger: { entry_id: "e1", status: "paid", paid_node_id: "n9", paid_quote: "문이 열렸다" },
              summary: "회수로 표시: 은빛 열쇠",
            }),
          ],
          { id: "p-1", purpose: "organize", summary: "12화" },
        ),
        batch([item({ id: "item-2", proposal_id: "p-2" })], { id: "p-2", summary: "다른 묶음" }),
      ],
    });
    renderInbox({ onOpenNode });

    expect(await screen.findByText("회수로 표시: 은빛 열쇠")).toBeInTheDocument();
    expect(screen.getByRole("heading", { name: /원장/ })).toBeInTheDocument();
    const quotes = screen.getByTestId("proposal-ledger-led-1");
    expect(quotes.textContent).toContain("회수한 곳");
    expect(quotes.textContent).toContain("“문이 열렸다”");
    await userEvent.click(quotes.querySelector("button") as HTMLButtonElement);
    expect(onOpenNode).toHaveBeenCalledWith("n9");
    expect(screen.getByRole("option", { name: "자동 정리 · 12화" })).toBeInTheDocument();
  });

  it("lists items with their summary", async () => {
    mocks.list.mockResolvedValue({ proposals: [batch([item()])] });
    renderInbox();
    expect(await screen.findByText("새 인물: 하린 — 검술 사범")).toBeTruthy();
  });

  it("shows evidence quotes and breadcrumbs", async () => {
    mocks.list.mockResolvedValue({
      proposals: [
        batch([
          item({ evidence: [{ node_id: "n1", paragraph: 1, quote: "하린은 검을 뽑았다", breadcrumb: "1부 / 1장 / 씬 1" }] }),
        ]),
      ],
    });
    renderInbox();
    expect(await screen.findByText("“하린은 검을 뽑았다”")).toBeTruthy();
    expect(screen.getByText("1부 / 1장 / 씬 1")).toBeTruthy();
  });

  it("applies the selected item", async () => {
    mocks.list.mockResolvedValue({ proposals: [batch([item()])] });
    mocks.accept.mockResolvedValue({ items: [item({ status: "accepted", result: { created_id: "e-1" } })] });
    const user = userEvent.setup();
    renderInbox();
    await screen.findByText("새 인물: 하린 — 검술 사범");
    await user.click(screen.getByRole("checkbox"));
    await user.click(screen.getByRole("button", { name: "선택 항목 적용" }));
    await waitFor(() => expect(mocks.accept).toHaveBeenCalledWith("project-1", ["item-1"], undefined));
  });

  // story-assist Phase 4 (4.C.2): accepting a purpose=forecast structural
  // batch returns undo_batch_ids; the inbox offers a revert button for it
  // until the next accept/reject, or until it is used.
  it("offers a revert button after accepting a structural batch, and it calls proposals.undo", async () => {
    mocks.list.mockResolvedValue({ proposals: [batch([item()])] });
    mocks.accept.mockResolvedValue({
      items: [item({ status: "accepted", result: { created_id: "n-1" }, undo_batch_id: "batch-1" })],
      undo_batch_ids: ["batch-1"],
    });
    mocks.undo.mockResolvedValue({ ok: true });
    const user = userEvent.setup();
    renderInbox();
    await screen.findByText("새 인물: 하린 — 검술 사범");
    await user.click(screen.getByRole("checkbox"));
    await user.click(screen.getByRole("button", { name: "선택 항목 적용" }));

    const undoButton = await screen.findByTestId("proposal-inbox-undo");
    await user.click(undoButton);
    expect(mocks.undo).toHaveBeenCalledWith("project-1", "batch-1");
    await waitFor(() => expect(screen.queryByTestId("proposal-inbox-undo")).not.toBeInTheDocument());
  });

  // Review finding (round 5, 2026-10-25): with batchFilter=="all", the
  // writer can select structural items from two DIFFERENT proposals (two
  // separate outline-reflection batches) and apply them together. accept.go
  // then creates one undo batch PER proposal, so undo_batch_ids can have
  // more than one entry — keeping only the first used to leave the second
  // batch with no revert button at all.
  it("offers one revert button per undo batch when a single accept spans two proposals", async () => {
    const itemA = item({ id: "item-a", proposal_id: "p-a", summary: "묶음 A 구조 항목" });
    const itemB = item({ id: "item-b", proposal_id: "p-b", summary: "묶음 B 구조 항목" });
    mocks.list.mockResolvedValue({
      proposals: [batch([itemA], { id: "p-a" }), batch([itemB], { id: "p-b" })],
    });
    mocks.accept.mockResolvedValue({
      items: [
        item({ id: "item-a", status: "accepted", result: { created_id: "n-a" }, undo_batch_id: "batch-A" }),
        item({ id: "item-b", status: "accepted", result: { created_id: "n-b" }, undo_batch_id: "batch-B" }),
      ],
      undo_batch_ids: ["batch-A", "batch-B"],
    });
    mocks.undo.mockResolvedValue({ ok: true });
    const user = userEvent.setup();
    renderInbox();
    await screen.findByText("묶음 A 구조 항목");
    await screen.findByText("묶음 B 구조 항목");
    const checkboxes = screen.getAllByRole("checkbox");
    await user.click(checkboxes[0]);
    await user.click(checkboxes[1]);
    await user.click(screen.getByRole("button", { name: "선택 항목 적용" }));

    const undoButtons = await screen.findAllByTestId("proposal-inbox-undo");
    expect(undoButtons).toHaveLength(2);

    // Revert the SECOND batch — the one a single-id implementation would
    // have silently dropped.
    await user.click(undoButtons[1]);
    expect(mocks.undo).toHaveBeenCalledWith("project-1", "batch-B");

    // The first batch's own revert button must still be there — undoing
    // one batch must not clear the other.
    await waitFor(() => expect(screen.getAllByTestId("proposal-inbox-undo")).toHaveLength(1));
    expect(mocks.undo).not.toHaveBeenCalledWith("project-1", "batch-A");
  });

  it("does not offer a revert button when accept returns no undo batch", async () => {
    mocks.list.mockResolvedValue({ proposals: [batch([item()])] });
    mocks.accept.mockResolvedValue({ items: [item({ status: "accepted", result: { created_id: "e-1" } })] });
    const user = userEvent.setup();
    renderInbox();
    await screen.findByText("새 인물: 하린 — 검술 사범");
    await user.click(screen.getByRole("checkbox"));
    await user.click(screen.getByRole("button", { name: "선택 항목 적용" }));
    await waitFor(() => expect(mocks.accept).toHaveBeenCalled());
    expect(screen.queryByTestId("proposal-inbox-undo")).not.toBeInTheDocument();
  });

  it("auto-selects an unmet dependency and notes it", async () => {
    const entityItem = item({ id: "e-item", summary: "새 인물: 하린" });
    const relItem = item({
      id: "rel-item",
      op_type: "create_relationship",
      op: { op: "create_relationship", from_ref: "e1", to_ref: "e1", label: "스승" },
      summary: "관계: 하린 → 하린 (스승)",
      depends_on: ["e-item"],
    });
    mocks.list.mockResolvedValue({ proposals: [batch([entityItem, relItem])] });
    const user = userEvent.setup();
    renderInbox();
    await screen.findByText("관계: 하린 → 하린 (스승)");
    expect(screen.getByText("'새 인물: 하린' 생성이 먼저 필요")).toBeTruthy();

    const relRow = screen.getByText("관계: 하린 → 하린 (스승)").closest(".pi-row") as HTMLElement;
    const relCheckbox = relRow.querySelector("input[type=checkbox]") as HTMLInputElement;
    await user.click(relCheckbox);

    const entityRow = screen.getByText("새 인물: 하린").closest(".pi-row") as HTMLElement;
    const entityCheckbox = entityRow.querySelector("input[type=checkbox]") as HTMLInputElement;
    expect(entityCheckbox.checked).toBe(true);
  });

  // A failed entity is exactly what a relationship's retry needs back in the
  // same call, or the retry fails on the dependency again.
  it("auto-selects a failed dependency too", async () => {
    const entityItem = item({
      id: "e-item",
      summary: "새 인물: 하린",
      status: "failed",
      result: { error: "constraint failed" },
    });
    const relItem = item({
      id: "rel-item",
      op_type: "create_relationship",
      op: { op: "create_relationship", from_ref: "e1", to_ref: "e1", label: "스승" },
      summary: "관계: 하린 → 하린 (스승)",
      depends_on: ["e-item"],
      status: "failed",
      result: { error: 'depends on "하린", which has not been accepted', code: "dependency_missing" },
    });
    mocks.list.mockResolvedValue({ proposals: [batch([entityItem, relItem])] });
    const user = userEvent.setup();
    renderInbox();
    await screen.findByText("관계: 하린 → 하린 (스승)");
    expect(screen.queryByText(/has not been accepted/)).toBeNull();

    const relRow = screen.getByText("관계: 하린 → 하린 (스승)").closest(".pi-row") as HTMLElement;
    await user.click(relRow.querySelector("input[type=checkbox]") as HTMLInputElement);

    const entityRow = screen.getByText("새 인물: 하린").closest(".pi-row") as HTMLElement;
    expect((entityRow.querySelector("input[type=checkbox]") as HTMLInputElement).checked).toBe(true);
  });

  it("words a name taken by another kind in the writer's language", async () => {
    mocks.list.mockResolvedValue({
      proposals: [
        batch([
          item({
            status: "failed",
            result: { error: '"하린" is already a place in this work', code: "name_taken" },
          }),
        ]),
      ],
    });
    renderInbox();
    expect(await screen.findByText(/이미 다른 종류로 쓰이는 이름입니다/)).toBeTruthy();
    expect(screen.queryByText(/is already a place/)).toBeNull();
  });

  it("converts a duplicate candidate into an alias of the existing entity", async () => {
    mocks.list.mockResolvedValue({
      proposals: [
        batch([
          item({
            duplicates: [{ entity_id: "existing-1", name: "김민호", kind: "character", matched: "exact" }],
          }),
        ]),
      ],
    });
    mocks.accept.mockResolvedValue({ items: [item({ status: "accepted", result: { created_id: "existing-1" } })] });
    const user = userEvent.setup();
    renderInbox();
    await screen.findByText("같은 대상일 수 있음: 김민호(인물)");
    await user.click(screen.getByRole("button", { name: "기존 김민호에 별칭으로" }));
    await user.click(screen.getByRole("button", { name: "선택 항목 적용" }));
    await waitFor(() =>
      expect(mocks.accept).toHaveBeenCalledWith("project-1", ["item-1"], {
        "item-1": { op: "update_entity", entity_id: "existing-1", aliases: ["하린"] },
      }),
    );
  });

  it("applies an edit before accepting", async () => {
    mocks.list.mockResolvedValue({ proposals: [batch([item()])] });
    mocks.accept.mockResolvedValue({ items: [item({ status: "accepted", result: { created_id: "e-1" } })] });
    const user = userEvent.setup();
    renderInbox();
    await screen.findByText("새 인물: 하린 — 검술 사범");
    await user.click(screen.getByRole("button", { name: "편집" }));
    const nameInput = screen.getByDisplayValue("하린");
    await user.clear(nameInput);
    await user.type(nameInput, "하린(수정)");
    await user.click(screen.getByRole("checkbox"));
    await user.click(screen.getByRole("button", { name: "선택 항목 적용" }));
    await waitFor(() =>
      expect(mocks.accept).toHaveBeenCalledWith(
        "project-1",
        ["item-1"],
        expect.objectContaining({ "item-1": expect.objectContaining({ name: "하린(수정)" }) }),
      ),
    );
  });

  it("shows a failure on the item after a partial accept failure", async () => {
    // The list refetch after accept reflects what the engine actually
    // stored — the failed status and its error — not the UI's optimistic
    // guess, so the mock's second call simulates that.
    mocks.list
      .mockResolvedValueOnce({ proposals: [batch([item()])] })
      .mockResolvedValueOnce({
        proposals: [batch([item({ status: "failed", result: { error: "create_entity: name required" } })])],
      });
    mocks.accept.mockResolvedValue({
      items: [item({ status: "failed", result: { error: "create_entity: name required" } })],
    });
    const user = userEvent.setup();
    renderInbox();
    await screen.findByText("새 인물: 하린 — 검술 사범");
    await user.click(screen.getByRole("checkbox"));
    await user.click(screen.getByRole("button", { name: "선택 항목 적용" }));
    expect(await screen.findByText("create_entity: name required")).toBeTruthy();
  });

  it("refetches when the engine reports a propose or accept/reject event", async () => {
    mocks.list.mockResolvedValue({ proposals: [batch([item()])] });
    renderInbox();
    await screen.findByText("새 인물: 하린 — 검술 사범");
    expect(mocks.list).toHaveBeenCalledTimes(1);

    act(() => {
      events.listeners.get("mcp-changed")?.({ payload: { project_id: "project-1", tool: "linetta_propose_story_ops" } });
    });
    await waitFor(() => expect(mocks.list).toHaveBeenCalledTimes(2));

    act(() => {
      events.listeners.get("proposals-changed")?.({ payload: { project_id: "project-1" } });
    });
    await waitFor(() => expect(mocks.list).toHaveBeenCalledTimes(3));
  });

  it("ignores events for a different project", async () => {
    mocks.list.mockResolvedValue({ proposals: [batch([item()])] });
    renderInbox();
    await screen.findByText("새 인물: 하린 — 검술 사범");
    expect(mocks.list).toHaveBeenCalledTimes(1);
    act(() => {
      events.listeners.get("mcp-changed")?.({ payload: { project_id: "other-project", tool: "linetta_propose_story_ops" } });
    });
    await new Promise((r) => setTimeout(r, 0));
    expect(mocks.list).toHaveBeenCalledTimes(1);
  });

  it("shows the empty state when there is nothing pending", async () => {
    mocks.list.mockResolvedValue({ proposals: [] });
    renderInbox();
    expect(await screen.findByText("쌓인 제안이 없습니다.")).toBeTruthy();
  });

  it("shows a reverting item as in-progress and disables its checkbox", async () => {
    mocks.list.mockResolvedValue({
      proposals: [batch([item({ status: "reverting", undo_batch_id: "batch-1" })])],
    });
    renderInbox();
    await screen.findByText("새 인물: 하린 — 검술 사범");
    expect(await screen.findByText("되돌리는 중 · 확인 필요")).toBeTruthy();
    const checkbox = screen.getByRole("checkbox", { name: "새 인물: 하린 — 검술 사범" });
    expect(checkbox).toBeDisabled();
  });

  it("never selects or accepts a reverting item alongside a pending one", async () => {
    mocks.list.mockResolvedValue({
      proposals: [
        batch([
          item({ id: "item-pending", status: "pending" }),
          item({ id: "item-reverting", status: "reverting", summary: "되돌리는 중 항목", undo_batch_id: "batch-1" }),
        ]),
      ],
    });
    mocks.accept.mockResolvedValue({
      items: [item({ id: "item-pending", status: "accepted", result: { created_id: "e-1" } })],
    });
    const user = userEvent.setup();
    renderInbox();
    await screen.findByText("되돌리는 중 항목");

    const revertingCheckbox = screen.getByRole("checkbox", { name: "되돌리는 중 항목" });
    expect(revertingCheckbox).toBeDisabled();
    await user.click(revertingCheckbox); // disabled — must not select it
    expect(revertingCheckbox).not.toBeChecked();

    const pendingCheckbox = screen.getByRole("checkbox", { name: "새 인물: 하린 — 검술 사범" });
    await user.click(pendingCheckbox);
    await user.click(screen.getByRole("button", { name: "선택 항목 적용" }));

    await waitFor(() => expect(mocks.accept).toHaveBeenCalledWith("project-1", ["item-pending"], undefined));
  });
});
