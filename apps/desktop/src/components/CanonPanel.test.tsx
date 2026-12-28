import { act, cleanup, render, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import type { ComponentProps } from "react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { I18nProvider } from "../lib/i18n";
import { CanonPanel } from "./CanonPanel";
import type { CanonMemory } from "./CanonPanel";
import type { Entity, EntityKind } from "../lib/types";

const events = vi.hoisted(() => ({ listeners: new Map<string, (event: { payload: unknown }) => void>() }));
vi.mock("@tauri-apps/api/event", () => ({
  listen: (name: string, listener: (event: { payload: unknown }) => void) => {
    events.listeners.set(name, listener);
    return Promise.resolve(() => events.listeners.delete(name));
  },
}));

const mocks = vi.hoisted(() => ({
  settingsGet: vi.fn(),
  worldEdit: vi.fn(),
  entitiesList: vi.fn(),
  entitiesCreate: vi.fn(),
  continuityList: vi.fn(),
  proposalsPendingCount: vi.fn().mockResolvedValue({ count: 0 }),
  pendingSettlement: vi.fn().mockResolvedValue({ enabled: false, items: [] }),
}));

vi.mock("../lib/rpc", () => ({
  agent: { worldEdit: mocks.worldEdit, cancel: vi.fn() },
  ledger: {
    list: vi.fn().mockResolvedValue({ entries: [], parts: [], labels: {} }),
    pendingSettlement: mocks.pendingSettlement,
  },
  // I18nProvider reads the language through the same module.
  settings: { get: mocks.settingsGet },
  entities: { list: mocks.entitiesList, create: mocks.entitiesCreate },
  continuity: {
    list: mocks.continuityList,
    setStatus: vi.fn(),
    openCounts: vi.fn().mockResolvedValue({ counts: {} }),
  },
  // story-assist Phase 3: the "제안함 N" badge is its own fetch.
  proposals: {
    pendingCount: mocks.proposalsPendingCount,
  },
}));

function entity(
  id: string,
  name: string,
  kind: EntityKind = "character",
  extra: Partial<Entity> = {},
): Entity {
  return {
    id,
    project_id: "project-1",
    kind,
    name,
    aliases: [],
    role: "",
    summary: "",
    attributes: {},
    created_at: 1,
    updated_at: 1,
    ...extra,
  };
}

const cast = [
  entity("e1", "해윤", "character", { role: "주인공", aliases: ["윤 선생"] }),
  entity("e2", "서린", "character", { summary: "해윤의 옛 동료." }),
  entity("e3", "청운관", "place"),
  entity("e4", "은장도", "item"),
];

function panel(props: Partial<ComponentProps<typeof CanonPanel>> = {}) {
  return (
    <I18nProvider>
      <CanonPanel
        projectId="project-1"
        onOpenEntity={vi.fn()}
        onClose={vi.fn()}
        {...props}
      />
    </I18nProvider>
  );
}

function renderPanel(props: Partial<ComponentProps<typeof CanonPanel>> = {}) {
  return render(panel(props));
}

/** Render, wait for the first load, then type into the search box. */
async function search(term: string) {
  renderPanel();
  await screen.findByText("해윤");
  await userEvent.type(screen.getByRole("searchbox"), term);
}

async function openLedger() {
  await userEvent.click(await screen.findByRole("button", { name: /^기록/ }));
  await userEvent.click(screen.getByRole("button", { name: /^작품 원장/ }));
}

const observation = (id: string, over = {}) => ({
  id, check_id: "c1", project_id: "project-1", node_id: "n1", category: "character", kind: "contradiction", severity: "high",
  summary: `모순 ${id}`, suggestion: "", paragraph_from: 1, paragraph_to: 1, quote: "", refs: [], status: "open", status_at: 0, created_at: 0, ...over,
});
const checked = (...observations: unknown[]) => ({ checks: [{
  id: "c1", project_id: "project-1", node_id: "n1", breadcrumb: "3화", content_version: 1, source: "agent", note: "", checked_at: 1, stale: false, observations,
}] });

describe("CanonPanel", () => {
  afterEach(cleanup);

  beforeEach(() => {
    vi.clearAllMocks();
    mocks.settingsGet.mockResolvedValue({ language: "ko" });
    mocks.entitiesList.mockResolvedValue(cast);
    mocks.continuityList.mockResolvedValue({ checks: [] });
    mocks.proposalsPendingCount.mockResolvedValue({ count: 0 });
    mocks.pendingSettlement.mockResolvedValue({ enabled: false, items: [] });
  });

  // longform Phase 6: the episodes waiting for settlement, above the ledger.
  it("shows the episodes waiting for settlement and opens one", async () => {
    const user = userEvent.setup();
    const onOpenNode = vi.fn();
    mocks.pendingSettlement.mockResolvedValue({
      enabled: true,
      items: [
        { node_id: "n12", label: "씬 1", parent_label: "12화" },
        { node_id: "n13", label: "13화" },
      ],
    });
    renderPanel({ onOpenNode });
    await openLedger();
    await user.click(await screen.findByRole("button", { name: "정산 대기 2화" }));
    await user.click(screen.getByRole("button", { name: "12화 · 씬 1" }));
    expect(onOpenNode).toHaveBeenCalledWith("n12");
    expect(screen.getByRole("button", { name: "13화" })).toBeTruthy();
  });

  it("shows nothing about settlement when it is off or nothing waits", async () => {
    mocks.pendingSettlement.mockResolvedValue({ enabled: false, items: [{ node_id: "n1", label: "1화" }] });
    const { unmount } = renderPanel();
    await openLedger();
    expect(screen.queryByText(/정산 대기/)).toBeNull();
    unmount();

    mocks.pendingSettlement.mockResolvedValue({ enabled: true, items: [] });
    renderPanel();
    await openLedger();
    expect(screen.queryByText(/정산 대기/)).toBeNull();
  });

  it("lists what the work registered, whatever the kind", async () => {
    renderPanel();
    await screen.findByText("해윤");
    expect(screen.getByText("청운관")).toBeTruthy();
    expect(screen.getByText("은장도")).toBeTruthy();
  });

  it("narrows to one kind when a tab is chosen", async () => {
    renderPanel();
    await screen.findByText("해윤");
    await userEvent.click(screen.getByRole("tab", { name: /장소/ }));
    expect(screen.getByText("청운관")).toBeTruthy();
    expect(screen.queryByText("해윤")).toBeNull();
  });

  it("finds a record by the alias used in the prose, not only its name", async () => {
    // The writer looks for what they typed, which is usually not the canonical
    // name — that is the whole reason aliases exist.
    await search("윤 선생");
    expect(screen.getByText("해윤")).toBeTruthy();
    expect(screen.queryByText("서린")).toBeNull();
  });

  it("searches the summary too", async () => {
    await search("옛 동료");
    expect(screen.getByText("서린")).toBeTruthy();
    expect(screen.queryByText("청운관")).toBeNull();
  });

  it("says so when the search matches nothing, instead of showing an empty box", async () => {
    await search("없는이름");
    expect(screen.getByText(/찾는 이름이 없습니다/)).toBeTruthy();
  });

  it("keeps a row to its name and role, or its kind when it has no role", async () => {
    renderPanel();
    const row = (await screen.findByText("해윤")).closest("button");
    expect(row?.textContent).toBe("해윤주인공");
    expect(screen.getByText("서린").closest("button")?.textContent).toBe("서린인물");
    expect(screen.queryByText("해윤의 옛 동료.")).toBeNull();
  });

  it("opens the record the writer clicked", async () => {
    const onOpenEntity = vi.fn();
    renderPanel({ onOpenEntity });
    await screen.findByText("해윤");
    await userEvent.click(screen.getByText("해윤"));
    expect(onOpenEntity).toHaveBeenCalledWith("e1");
  });

  it("tells an empty work where records come from", async () => {
    mocks.entitiesList.mockResolvedValue([]);
    renderPanel();
    expect(await screen.findByText(/아직 요소가 없습니다. \+로 추가하거나/)).toBeTruthy();
  });

  it("shows the failure rather than an empty list that looks like an empty work", async () => {
    mocks.entitiesList.mockRejectedValue(new Error("engine down"));
    renderPanel();
    expect(await screen.findByRole("alert")).toBeTruthy();
  });

  it("refetches when an agent changes the work", async () => {
    // The scenario the issue names: an agent says it added three characters,
    // and the open panel must not keep showing the old cast (#28).
    const { rerender } = renderPanel({ refreshKey: 0 });
    await screen.findByText("해윤");
    expect(mocks.entitiesList).toHaveBeenCalledTimes(1);

    mocks.entitiesList.mockResolvedValue([...cast, entity("e5", "도경")]);
    rerender(panel({ refreshKey: 1 }));
    await waitFor(() => expect(screen.getByText("도경")).toBeTruthy());
  });

  it("names the kind that is empty when others are not", async () => {
    mocks.entitiesList.mockResolvedValue(cast.filter((e) => e.kind !== "item"));
    renderPanel();
    await screen.findByText("해윤");
    await userEvent.click(screen.getByRole("tab", { name: "아이템" }));
    expect(screen.getByText("등록된 아이템이 없습니다.")).toBeTruthy();
  });

  describe("adding an element", () => {
    beforeEach(() => { mocks.entitiesCreate.mockImplementation(async (input) => entity("new", input.name, input.kind)); });

    it("takes the kind being looked at and opens the sheet, by keyboard alone", async () => {
      const onOpenEntity = vi.fn();
      renderPanel({ onOpenEntity });
      await screen.findByText("해윤");
      await userEvent.click(screen.getByRole("tab", { name: "장소" }));
      screen.getByRole("button", { name: "요소 추가" }).focus();
      await userEvent.keyboard("{Enter}");
      await userEvent.keyboard("  검은 우물 {Enter}");
      await waitFor(() => expect(onOpenEntity).toHaveBeenCalledWith("new"));
      expect(mocks.entitiesCreate).toHaveBeenCalledWith({ project_id: "project-1", name: "검은 우물", kind: "place" });
    });

    it("starts from a character under 전체 and can make every kind", async () => {
      for (const kind of ["character", "place", "item", "concept"] as const) {
        const { unmount } = renderPanel();
        await screen.findByText("해윤");
        await userEvent.click(screen.getByRole("button", { name: "요소 추가" }));
        const select = screen.getByRole("combobox", { name: "종류" });
        expect(select).toHaveValue("character");
        await userEvent.selectOptions(select, kind);
        await userEvent.type(screen.getByRole("textbox", { name: "이름" }), "새것");
        await userEvent.click(screen.getByRole("button", { name: "추가" }));
        await waitFor(() => expect(mocks.entitiesCreate).toHaveBeenLastCalledWith(expect.objectContaining({ kind })));
        unmount();
      }
    });

    it("leads to the element that already has the name", async () => {
      const onOpenEntity = vi.fn();
      renderPanel({ onOpenEntity });
      await screen.findByText("해윤");
      await userEvent.click(screen.getByRole("button", { name: "요소 추가" }));
      await userEvent.type(screen.getByRole("textbox", { name: "이름" }), "청운관{Enter}");
      await userEvent.click(await screen.findByRole("button", { name: "청운관 열기" }));
      expect(onOpenEntity).toHaveBeenCalledWith("e3");
      expect(mocks.entitiesCreate).not.toHaveBeenCalled();
    });
  });

  describe("screens", () => {
    it("loads neither the ledger nor its tables until its screen is opened", async () => {
      const { ledger } = await import("../lib/rpc");
      renderPanel();
      await screen.findByText("해윤");
      expect(ledger.list).not.toHaveBeenCalled();
      await openLedger();
      expect(ledger.list).toHaveBeenCalled();
      expect(screen.getByRole("heading", { name: "작품 원장" })).toHaveFocus();
    });

    it("comes back to the same search and kind with Escape or the back button", async () => {
      renderPanel();
      await screen.findByText("해윤");
      await userEvent.click(screen.getByRole("tab", { name: "인물" }));
      await userEvent.type(screen.getByRole("searchbox"), "서");
      await openLedger();
      await userEvent.keyboard("{Escape}");
      expect(screen.getByRole("searchbox")).toHaveValue("서");
      expect(screen.getByRole("tab", { name: "인물" })).toHaveAttribute("aria-selected", "true");
      expect(screen.getByRole("heading", { name: "세계관" })).toHaveFocus();
      await openLedger();
      await userEvent.click(screen.getByRole("button", { name: "세계관" }));
      expect(screen.getByRole("searchbox")).toHaveValue("서");
    });

    it("goes straight to the scene's open observations when asked, and only once", async () => {
      const memory: { current: CanonMemory | null } = { current: null };
      const { rerender, unmount } = renderPanel({ nodeId: "n1", memory });
      await screen.findByText("해윤");
      rerender(panel({ nodeId: "n1", memory, continuityFocusRequest: 1 }));
      expect(screen.getByRole("heading", { name: "연속성 점검" })).toHaveFocus();
      expect(screen.getByTestId("continuity-scope-scene")).toHaveAttribute("aria-selected", "true");
      expect(screen.getByTestId("continuity-status-open")).toHaveAttribute("aria-selected", "true");
      await userEvent.keyboard("{Escape}");
      await userEvent.type(screen.getByRole("searchbox"), "해");
      // A sheet takes the slot and gives it back.
      unmount();
      const again = renderPanel({ nodeId: "n1", memory, continuityFocusRequest: 1 });
      expect(await screen.findByRole("searchbox")).toHaveValue("해");
      again.unmount();
      renderPanel({ nodeId: "n1", memory, continuityFocusRequest: 2 });
      expect(screen.getByRole("heading", { name: "연속성 점검" })).toBeTruthy();
    });

    it("forgets where it was in another work", async () => {
      const memory = { current: { projectId: "other", screen: "ledger", kind: "item", query: "x", scroll: 9, focusRequest: null } as CanonMemory };
      renderPanel({ memory });
      expect(await screen.findByText("해윤")).toBeTruthy();
      expect(screen.getByRole("searchbox")).toHaveValue("");
    });
  });

  describe("확인할 것", () => {
    it("adds pending suggestions and open contradictions, and leaves opinions out", async () => {
      mocks.proposalsPendingCount.mockResolvedValue({ count: 3 });
      mocks.continuityList.mockResolvedValue(checked(
        observation("하나"), observation("둘", { status: "resolved" }), observation("셋", { category: "readability" }), observation("넷", { kind: "gap" }),
      ));
      const onOpenProposals = vi.fn();
      renderPanel({ onOpenProposals });
      await userEvent.click(await screen.findByRole("button", { name: /^확인할 것\s*4$/ }));
      expect(await screen.findByText("모순 하나")).toBeTruthy();
      expect(screen.queryByText("모순 셋")).toBeNull();
      await userEvent.click(screen.getByRole("button", { name: /^제안함\s*3$/ }));
      expect(onOpenProposals).toHaveBeenCalledTimes(1);
    });

    it("shows no number and says so when nothing waits", async () => {
      renderPanel();
      await userEvent.click(await screen.findByRole("button", { name: "확인할 것" }));
      expect(screen.getByText("확인할 것이 없습니다.")).toBeTruthy();
    });
  });

  it("shows similar elements to review, and only points them out", async () => {
    mocks.worldEdit.mockResolvedValue({ started: true, run_id: "r1" });
    const onOpenEntity = vi.fn();
    renderPanel({ ai: { blocked: null }, onOpenEntity });
    await screen.findByText("해윤");
    await userEvent.click(screen.getByRole("button", { name: "여러 요소를 AI로 정리하기" }));
    await userEvent.click(screen.getByRole("button", { name: "비슷한 요소 찾기" }));
    await screen.findByText("살펴보고 있습니다…");
    act(() => events.listeners.get("agent-world")!({ payload: {
      project_id: "project-1", run_id: "r1", action: "similar", outcome: "done", item_ids: [],
      similar: [
        { a: "e1", a_name: "해윤", b: "e2", b_name: "서린", reason: "같은 직책" },
        { a: "e1", a_name: "해윤", b: "gone", b_name: "지운 요소", reason: "없는 요소" },
      ],
    } }));
    await userEvent.click(screen.getByRole("button", { name: "보기" }));
    expect(screen.getByText("같은 직책")).toBeInTheDocument();
    expect(screen.queryByText("없는 요소")).toBeNull();
    await userEvent.click(screen.getByRole("button", { name: "서린" }));
    expect(onOpenEntity).toHaveBeenCalledWith("e2");
    await userEvent.click(screen.getByRole("button", { name: "지우기" }));
    expect(screen.getByText("확인할 것이 없습니다.")).toBeInTheDocument();
  });
});
