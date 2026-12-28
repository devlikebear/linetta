import { act, render, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { beforeEach, describe, expect, it, vi } from "vitest";
import { I18nProvider } from "../lib/i18n";
import type { ContinuityCheck } from "../lib/types";
import { ContinuitySection } from "./ContinuitySection";

const mocks = vi.hoisted(() => ({
  listeners: new Map<string, (e: { payload: unknown }) => void>(),
  list: vi.fn(),
  setStatus: vi.fn(),
  delete: vi.fn(),
  sampleCheck: vi.fn(),
}));
vi.mock("@tauri-apps/api/event", () => ({
  listen: (name: string, cb: (e: { payload: unknown }) => void) => {
    mocks.listeners.set(name, cb);
    return Promise.resolve(() => mocks.listeners.delete(name));
  },
}));
vi.mock("../lib/rpc", () => ({
  // I18nProvider reads the app language through the same module.
  settings: { get: vi.fn().mockResolvedValue({ language: "ko" }) },
  continuity: { list: mocks.list, setStatus: mocks.setStatus, delete: mocks.delete, sampleCheck: mocks.sampleCheck },
}));

function check(overrides: Partial<ContinuityCheck> = {}): ContinuityCheck {
  return {
    id: "check-1",
    project_id: "p",
    node_id: "n1",
    breadcrumb: "1부 / 1장 / 씬 1",
    content_version: 1,
    source: "agent",
    note: "",
    checked_at: Date.now() - 2 * 60000,
    stale: false,
    observations: [],
    ...overrides,
  };
}

function observation(overrides: Partial<ContinuityCheck["observations"][number]> = {}) {
  return {
    id: "obs-1",
    check_id: "check-1",
    project_id: "p",
    node_id: "n1",
    category: "character" as const,
    kind: "contradiction" as const,
    severity: "medium" as const,
    summary: "하린이 왼손잡이라는 설정과 맞지 않는다",
    suggestion: "",
    paragraph_from: 1,
    paragraph_to: 1,
    quote: "하린은 오른손으로 검을 뽑았다.",
    refs: [{ type: "entity" as const, id: "e-harin", label: "하린" }],
    status: "open" as const,
    status_at: Date.now(),
    created_at: Date.now(),
    ...overrides,
  };
}

function renderSection(props: Partial<Parameters<typeof ContinuitySection>[0]> = {}) {
  return render(
    <I18nProvider>
      <ContinuitySection projectId="p" nodeId="n1" {...props} />
    </I18nProvider>,
  );
}

describe("ContinuitySection", () => {
  beforeEach(() => {
    mocks.listeners.clear();
    mocks.list.mockReset().mockResolvedValue({ checks: [] });
    mocks.setStatus.mockReset();
    mocks.delete.mockReset().mockResolvedValue({ ok: true });
  });

  it("opens the selected setting across scenes and reveals the affected sentence", async () => {
    mocks.list.mockResolvedValue({ checks: [
      check({ note: "영향 검사: 손 [ledger:l1]", node_id: "n2", observations: [observation({ node_id: "n2" })] }),
      check({ id: "other", observations: [observation({ id: "other", summary: "다른 지적" })] }),
    ] });
    const onRevealPassage = vi.fn();
    renderSection({ focusRequest: 1, impactTarget: { key: "ledger:l1", since: 0 }, onRevealPassage });
    const hit = await screen.findByRole("button", { name: /하린은 오른손으로/ });
    expect(mocks.list).toHaveBeenCalledWith("p", undefined);
    expect(screen.queryByText("다른 지적")).toBeNull();
    await userEvent.click(hit);
    expect(onRevealPassage).toHaveBeenCalledWith(expect.objectContaining({ nodeId: "n2", paragraphFrom: 1, quote: observation().quote }));
    await userEvent.click(screen.getByRole("checkbox", { name: "이번 검사 결과만 보기" }));
    await screen.findByText("다른 지적");
  });

  it("keeps earlier findings in history when a repeat scan finds nothing", async () => {
    mocks.list.mockResolvedValue({ checks: [
      check({ note: "영향 검사: 손 [ledger:l1]", checked_at: 100, observations: [observation()] }),
    ] });
    renderSection({ focusRequest: 2, impactTarget: { key: "ledger:l1", since: 200 } });
    await screen.findByText("이번 검사에서 기록된 지적이 없습니다.");
    await userEvent.click(screen.getByRole("checkbox", { name: "이번 검사 결과만 보기" }));
    await screen.findByText(observation().summary);
  });

  it("starts a sample check and says how many pairs it took", async () => {
    mocks.list.mockResolvedValue({ checks: [] });
    mocks.sampleCheck.mockResolvedValue({ pairs: 4 });
    renderSection();
    const button = await screen.findByRole("button", { name: "표본 대조" });
    button.click();
    await waitFor(() => expect(mocks.sampleCheck).toHaveBeenCalled());
    expect(await screen.findByText(/4쌍/)).toBeTruthy();
  });

  it("lists a check's observations, ref chip included", async () => {
    mocks.list.mockResolvedValue({ checks: [check({ observations: [observation()] })] });
    renderSection({ onOpenEntity: vi.fn() });

    expect(await screen.findByText("하린이 왼손잡이라는 설정과 맞지 않는다")).toBeInTheDocument();
    expect(screen.getByText(/하린은 오른손으로 검을 뽑았다/)).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "하린" })).toBeInTheDocument();
  });

  it("opens the scene at the cited paragraph and quote from the ¶ line", async () => {
    mocks.list.mockResolvedValue({
      checks: [check({ observations: [observation({ paragraph_from: 4, paragraph_to: 5 })] })],
    });
    const onRevealPassage = vi.fn();
    renderSection({ onRevealPassage });

    const passage = await screen.findByRole("button", { name: /¶4–5/ });
    passage.click();
    expect(onRevealPassage).toHaveBeenCalledWith({
      nodeId: "n1",
      paragraphFrom: 4,
      paragraphTo: 5,
      quote: "하린은 오른손으로 검을 뽑았다.",
    });
  });

  it("keeps the ¶ line as plain text when there is nowhere to open it", async () => {
    mocks.list.mockResolvedValue({ checks: [check({ observations: [observation()] })] });
    renderSection();

    expect(await screen.findByText(/하린은 오른손으로 검을 뽑았다/)).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: /¶1/ })).toBeNull();
  });

  it("opens a scene ref at the paragraph it names", async () => {
    mocks.list.mockResolvedValue({
      checks: [check({
        observations: [observation({
          refs: [{ type: "scene" as const, id: "n0", label: "1화 · 첫 장면", paragraph: 7, quote: "하린은 왼손으로 펜을 쥐었다." }],
        })],
      })],
    });
    const onRevealPassage = vi.fn();
    const onOpenNode = vi.fn();
    renderSection({ onRevealPassage, onOpenNode });

    (await screen.findByRole("button", { name: "1화 · 첫 장면 · ¶7" })).click();
    expect(onRevealPassage).toHaveBeenCalledWith({ nodeId: "n0", paragraphFrom: 7, quote: "하린은 왼손으로 펜을 쥐었다." });
    expect(onOpenNode).not.toHaveBeenCalled();
  });

  it("shows a clean check as 'no issues' rather than an empty list", async () => {
    mocks.list.mockResolvedValue({ checks: [check({ observations: [] })] });
    renderSection();

    expect(await screen.findByText(/문제 없음/)).toBeInTheDocument();
  });

  it("shows a stale badge when the scene changed since the check", async () => {
    mocks.list.mockResolvedValue({ checks: [check({ stale: true, observations: [observation()] })] });
    renderSection();

    expect(await screen.findByText("본문이 바뀜 · 다시 점검")).toBeInTheDocument();
  });

  // longform Phase 7: the settlement pass reports a leaked secret or a
  // character acting on what they cannot know as ordinary observations, told
  // apart only by the opening words. They need no flow of their own.
  it("lists secret-leak and knowledge reports like any other and resolves them the same way", async () => {
    mocks.list.mockResolvedValue({
      checks: [check({
        observations: [
          observation({ id: "obs-leak", summary: "비밀 누설: 서술자가 하람의 정체를 단정했다" }),
          observation({ id: "obs-knows", summary: "앎 위반: 서린이 모르는 암호로 문을 열었다" }),
        ],
      })],
    });
    mocks.setStatus.mockResolvedValue({ ...observation({ id: "obs-leak" }), status: "resolved" });
    const user = userEvent.setup();
    renderSection();

    expect(await screen.findByText("비밀 누설: 서술자가 하람의 정체를 단정했다")).toBeInTheDocument();
    expect(screen.getByText("앎 위반: 서린이 모르는 암호로 문을 열었다")).toBeInTheDocument();
    await user.click(screen.getAllByRole("button", { name: "해결됨" })[0]);
    await waitFor(() => expect(mocks.setStatus).toHaveBeenCalledWith("obs-leak", "resolved"));
  });

  it("moves an observation to resolved and reflects it without a refetch", async () => {
    mocks.list.mockResolvedValue({ checks: [check({ observations: [observation()] })] });
    mocks.setStatus.mockResolvedValue({ ...observation(), status: "resolved" });
    const user = userEvent.setup();
    renderSection();

    await screen.findByText("하린이 왼손잡이라는 설정과 맞지 않는다");
    await user.click(screen.getByRole("button", { name: "해결됨" }));

    await waitFor(() => expect(mocks.setStatus).toHaveBeenCalledWith("obs-1", "resolved"));
    // The "열림" tab is still selected, so a resolved observation drops out
    // of the current view — it moved, it did not merely change label.
    expect(screen.queryByText("하린이 왼손잡이라는 설정과 맞지 않는다")).not.toBeInTheDocument();
  });

  it("reopens a dismissed observation via a dedicated action label, not the status label", async () => {
    mocks.list.mockResolvedValue({
      checks: [check({ observations: [observation({ id: "obs-dismissed", status: "dismissed" })] })],
    });
    mocks.setStatus.mockResolvedValue({ ...observation(), status: "open" });
    const user = userEvent.setup();
    renderSection();

    await screen.findByTestId("continuity-status-dismissed");
    await user.click(screen.getByTestId("continuity-status-dismissed"));
    await screen.findByText("하린이 왼손잡이라는 설정과 맞지 않는다");

    // "다시 열기" (reopen), not "열림" (the open status label) — the
    // button describes the action it takes, not a state it shows.
    const reopenButton = await screen.findByRole("button", { name: "다시 열기" });
    expect(screen.queryByRole("button", { name: "열림" })).not.toBeInTheDocument();

    await user.click(reopenButton);
    await waitFor(() => expect(mocks.setStatus).toHaveBeenCalledWith("obs-dismissed", "open"));
  });

  it("filters by status tab", async () => {
    mocks.list.mockResolvedValue({
      checks: [
        check({
          observations: [
            observation({ id: "obs-open", status: "open" }),
            observation({ id: "obs-dismissed", status: "dismissed", summary: "무시된 관찰" }),
          ],
        }),
      ],
    });
    const user = userEvent.setup();
    renderSection();

    await screen.findByText("하린이 왼손잡이라는 설정과 맞지 않는다");
    expect(screen.queryByText("무시된 관찰")).not.toBeInTheDocument();

    await user.click(screen.getByTestId("continuity-status-dismissed"));
    expect(await screen.findByText("무시된 관찰")).toBeInTheDocument();
    expect(screen.queryByText("하린이 왼손잡이라는 설정과 맞지 않는다")).not.toBeInTheDocument();
  });

  it("switches scope between this scene and the whole work", async () => {
    mocks.list.mockResolvedValue({ checks: [] });
    const user = userEvent.setup();
    renderSection();

    await waitFor(() => expect(mocks.list).toHaveBeenCalledWith("p", "n1"));

    await user.click(screen.getByTestId("continuity-scope-work"));
    await waitFor(() => expect(mocks.list).toHaveBeenCalledWith("p", undefined));
  });

  it("scopes to the current scene and switches to the open tab when focusRequest changes", async () => {
    mocks.list.mockResolvedValue({ checks: [] });
    const user = userEvent.setup();
    const { rerender } = render(
      <I18nProvider>
        <ContinuitySection projectId="p" nodeId="n1" focusRequest={null} />
      </I18nProvider>,
    );
    await waitFor(() => expect(mocks.list).toHaveBeenCalledWith("p", "n1"));

    // Move away from the defaults first, so the assertions below prove the
    // focusRequest handler actually reset them rather than finding them
    // already at their initial values.
    await user.click(screen.getByTestId("continuity-scope-work"));
    await user.click(screen.getByTestId("continuity-status-dismissed"));
    mocks.list.mockClear();

    rerender(
      <I18nProvider>
        <ContinuitySection projectId="p" nodeId="n1" focusRequest={1} />
      </I18nProvider>,
    );

    expect(screen.getByTestId("continuity-scope-scene")).toHaveAttribute("aria-selected", "true");
    expect(screen.getByTestId("continuity-status-open")).toHaveAttribute("aria-selected", "true");
    await waitFor(() => expect(mocks.list).toHaveBeenCalledWith("p", "n1"));
  });

  it("ignores a focusRequest that has not changed, so it does not undo what the writer chose since", async () => {
    mocks.list.mockResolvedValue({ checks: [] });
    const user = userEvent.setup();
    const section = () => (
      <I18nProvider>
        <ContinuitySection projectId="p" nodeId="n1" focusRequest={1} />
      </I18nProvider>
    );
    const { rerender } = render(section());
    await user.click(await screen.findByTestId("continuity-status-dismissed"));
    rerender(section());
    expect(screen.getByTestId("continuity-status-dismissed")).toHaveAttribute("aria-selected", "true");
  });

  it("gathers only the work's open contradictions when asked to", async () => {
    mocks.list.mockResolvedValue({ checks: [check({ observations: [
      observation({ id: "a", kind: "contradiction", summary: "눈 색이 다르다" }),
      observation({ id: "b", kind: "contradiction", status: "dismissed", summary: "무시한 모순" }),
      observation({ id: "c", kind: "question", summary: "모호한 문장" }),
      observation({ id: "d", kind: "contradiction", category: "pacing" as never, summary: "전개가 느리다" }),
    ] })] });
    render(<I18nProvider><ContinuitySection projectId="p" nodeId="n1" contradictionsOnly /></I18nProvider>);
    expect(await screen.findByText("눈 색이 다르다")).toBeInTheDocument();
    for (const other of ["무시한 모순", "모호한 문장", "전개가 느리다"]) expect(screen.queryByText(other)).toBeNull();
    expect(screen.queryByTestId("continuity-status-open")).toBeNull();
    expect(mocks.list).toHaveBeenCalledWith("p", undefined);
  });

  it("shows the empty-work message when nothing has ever been checked", async () => {
    mocks.list.mockResolvedValue({ checks: [] });
    renderSection();

    expect(await screen.findByText(/아직 점검한 기록이 없습니다/)).toBeInTheDocument();
  });

  it("refetches when the engine reports a new report_continuity call", async () => {
    mocks.list.mockResolvedValue({ checks: [] });
    renderSection();

    await waitFor(() => expect(mocks.list).toHaveBeenCalledTimes(1));
    mocks.list.mockResolvedValue({ checks: [check({ observations: [observation()] })] });

    act(() => {
      mocks.listeners.get("mcp-changed")?.({ payload: { project_id: "p", tool: "linetta_report_continuity" } });
    });

    await waitFor(() => expect(mocks.list).toHaveBeenCalledTimes(2));
    expect(await screen.findByText("하린이 왼손잡이라는 설정과 맞지 않는다")).toBeInTheDocument();
  });

  it("refetches when an agent settles observations", async () => {
    mocks.list.mockResolvedValue({ checks: [check({ observations: [observation()] })] });
    renderSection();
    await screen.findByText("하린이 왼손잡이라는 설정과 맞지 않는다");

    mocks.list.mockResolvedValue({ checks: [] });
    act(() => {
      mocks.listeners.get("mcp-changed")?.({ payload: { project_id: "p", tool: "linetta_update_continuity" } });
    });

    await waitFor(() => expect(mocks.list).toHaveBeenCalledTimes(2));
    await waitFor(() =>
      expect(screen.queryByText("하린이 왼손잡이라는 설정과 맞지 않는다")).not.toBeInTheDocument(),
    );
  });

  // The engine drops a check its last observation left, so the screen has to
  // ask again: keeping the empty check would read as "문제 없음".
  it("deletes an observation and refetches rather than showing an emptied check as clean", async () => {
    mocks.list.mockResolvedValue({ checks: [check({ observations: [observation()] })] });
    const user = userEvent.setup();
    renderSection();
    await screen.findByText("하린이 왼손잡이라는 설정과 맞지 않는다");

    mocks.list.mockResolvedValue({ checks: [] });
    await user.click(screen.getByRole("button", { name: "삭제" }));

    await waitFor(() => expect(mocks.delete).toHaveBeenCalledWith("obs-1"));
    await waitFor(() => expect(mocks.list).toHaveBeenCalledTimes(2));
    expect(screen.queryByText(/문제 없음/)).not.toBeInTheDocument();
  });

  it("ignores an mcp-changed event for a different work", async () => {
    mocks.list.mockResolvedValue({ checks: [] });
    renderSection();
    await waitFor(() => expect(mocks.list).toHaveBeenCalledTimes(1));

    act(() => {
      mocks.listeners.get("mcp-changed")?.({ payload: { project_id: "other", tool: "linetta_report_continuity" } });
    });

    // Give any stray refetch a turn to happen before asserting it did not.
    await Promise.resolve();
    expect(mocks.list).toHaveBeenCalledTimes(1);
  });

  it("opens the scene from a scene ref chip", async () => {
    const onOpenNode = vi.fn();
    mocks.list.mockResolvedValue({
      checks: [
        check({
          observations: [
            observation({ refs: [{ type: "scene", id: "n-prev", label: "1부 / 서장" }] }),
          ],
        }),
      ],
    });
    const user = userEvent.setup();
    renderSection({ onOpenNode });

    const chip = await screen.findByRole("button", { name: "1부 / 서장" });
    await user.click(chip);
    expect(onOpenNode).toHaveBeenCalledWith("n-prev");
  });

  // onOpenFact takes only the id: the caller (Workspace.tsx) scrolls to and
  // highlights the card that already exists by id, rather than prefilling
  // a new-card draft with its claim text (code review caught that risking
  // a duplicate card).
  it("opens the Fact Book from a fact ref chip by id", async () => {
    const onOpenFact = vi.fn();
    mocks.list.mockResolvedValue({
      checks: [
        check({
          observations: [
            observation({ refs: [{ type: "fact", id: "f-1", label: "하린은 왼손잡이다" }] }),
          ],
        }),
      ],
    });
    const user = userEvent.setup();
    renderSection({ onOpenFact });

    const chip = await screen.findByRole("button", { name: "하린은 왼손잡이다" });
    await user.click(chip);
    expect(onOpenFact).toHaveBeenCalledWith("f-1");
  });

  it("renders a ref chip as plain text when no handler is wired", async () => {
    mocks.list.mockResolvedValue({ checks: [check({ observations: [observation()] })] });
    renderSection({ onOpenEntity: undefined });

    await screen.findByText("하린이 왼손잡이라는 설정과 맞지 않는다");
    expect(screen.queryByRole("button", { name: "하린" })).not.toBeInTheDocument();
    expect(screen.getByText("하린")).toBeInTheDocument();
  });

  it("surfaces a load error", async () => {
    mocks.list.mockRejectedValue(new Error("network down"));
    renderSection();

    await waitFor(() => expect(screen.getByRole("alert")).toBeInTheDocument());
  });

  it("does not show the scope toggle when there is no open scene", async () => {
    mocks.list.mockResolvedValue({ checks: [] });
    render(
      <I18nProvider>
        <ContinuitySection projectId="p" />
      </I18nProvider>,
    );

    await waitFor(() => expect(mocks.list).toHaveBeenCalledWith("p", undefined));
    expect(screen.queryByTestId("continuity-scope-scene")).not.toBeInTheDocument();
  });

  it("groups several checks of the same scene, keeping the latest check's own metadata", async () => {
    mocks.list.mockResolvedValue({
      checks: [
        check({ id: "check-2", checked_at: Date.now(), observations: [] }),
        check({ id: "check-1", checked_at: Date.now() - 600000, observations: [observation({ status: "dismissed" })] }),
      ],
    });
    const user = userEvent.setup();
    renderSection();

    // "문제 없음" is about the latest check (zero observations), yet the
    // earlier check's still-open judgement must still surface once the
    // writer looks at the "무시" tab.
    expect(await screen.findByText(/문제 없음/)).toBeInTheDocument();
    await user.click(screen.getByTestId("continuity-status-dismissed"));
    expect(await screen.findByText("하린이 왼손잡이라는 설정과 맞지 않는다")).toBeInTheDocument();
  });
});
