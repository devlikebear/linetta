import { act, render, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import type { ComponentProps } from "react";
import { beforeEach, describe, expect, it, vi } from "vitest";
import type { Entity } from "../lib/types";
import { I18nProvider } from "../lib/i18n";
import { EntitySheet } from "./EntitySheet";

const events = vi.hoisted(() => ({ listeners: new Map<string, (event: { payload: unknown }) => void>() }));
vi.mock("@tauri-apps/api/event", () => ({
  listen: (name: string, listener: (event: { payload: unknown }) => void) => {
    events.listeners.set(name, listener);
    return Promise.resolve(() => events.listeners.delete(name));
  },
}));

const mocks = vi.hoisted(() => ({
  visuals: {
    getSheet: vi.fn(),
    setSheet: vi.fn().mockResolvedValue({}), listImages: vi.fn().mockResolvedValue([]),
    addImage: vi.fn(), getImage: vi.fn(), deleteImage: vi.fn(),
    getArtStyle: vi.fn().mockResolvedValue({ project_id: "project-1", style: "", negative_prompt: "", updated_at: 0 }),
    setArtStyle: vi.fn(),
  },
  entities: {
    get: vi.fn(),
    update: vi.fn(),
    delete: vi.fn(),
    scenes: vi.fn(),
  },
  relationships: {
    listByEntity: vi.fn(),
    delete: vi.fn(),
    change: vi.fn(),
  },
  factsAt: vi.fn(),
  ledgerList: vi.fn(),
  proposals: { list: vi.fn(), accept: vi.fn(), reject: vi.fn(), revertFields: vi.fn() },
  settingsGet: vi.fn(),
  illustrations: { list: vi.fn(), get: vi.fn() },
  publishApi: {
    connectStatus: vi.fn().mockResolvedValue({ state: "disconnected", site_url: "https://works.marvin-42.com" }),
    sheetGet: vi.fn().mockResolvedValue({ published: false }),
    sheetSet: vi.fn(),
  },
}));

vi.mock("../lib/rpc", () => ({
  proposals: mocks.proposals,
  agent: { worldEdit: vi.fn(), cancel: vi.fn() },
  visuals: mocks.visuals,
  entities: mocks.entities,
  ledger: { factsAt: mocks.factsAt, list: mocks.ledgerList },
  relationships: mocks.relationships,
  settings: {
    get: mocks.settingsGet,
  },
  publishApi: mocks.publishApi,
  illustrations: mocks.illustrations,
}));

const emptySheet = { entity_id: "entity-1", age_range: "", build: "", hair: "", outfit: "", signature: "", palette: "", notes: "", updated_at: 0 };

const baseEntity: Entity = {
  id: "entity-1",
  project_id: "project-1",
  kind: "character",
  name: "해진",
  aliases: [],
  role: "",
  summary: "",
  attributes: {},
  created_at: 1,
  updated_at: 1,
};

describe("EntitySheet", () => {
  beforeEach(() => {
    vi.clearAllMocks();
    events.listeners.clear();
    // mockReset, not just clearAllMocks: a queued mockResolvedValueOnce that a
    // test never consumed would otherwise become the next test's initial load.
    mocks.visuals.getSheet.mockReset().mockResolvedValue(emptySheet);
    mocks.relationships.listByEntity.mockResolvedValue([]);
    mocks.entities.scenes.mockResolvedValue([]);
    mocks.factsAt.mockResolvedValue([]);
    mocks.ledgerList.mockResolvedValue({ entries: [], parts: [], labels: {} });
    mocks.entities.update.mockImplementation(async (input) => ({ ...baseEntity, ...input }));
    mocks.settingsGet.mockResolvedValue({ language: "ko" });
    mocks.publishApi.connectStatus.mockResolvedValue({ state: "disconnected", site_url: "https://works.marvin-42.com" });
    mocks.publishApi.sheetGet.mockResolvedValue({ published: false });
  });

  const renderSheet = (props: Partial<ComponentProps<typeof EntitySheet>> = {}) => render(
    <I18nProvider>
      <EntitySheet entityId="entity-1" onClose={vi.fn()} {...props} />
    </I18nProvider>,
  );

  /** Text turns into its field when pressed. */
  const press = async (text: string) => userEvent.click(await screen.findByRole("button", { name: text }));
  const openVisuals = () => press("인물 비주얼 시트");

  it("refreshes the visual sheet and references after an MCP change", async () => {
    mocks.entities.get.mockResolvedValue(baseEntity);
    renderSheet();
    await openVisuals();
    await screen.findByLabelText("머리");
    // The field renders on commit, but the section subscribes in a passive
    // effect that can flush later; emitting before then is silently dropped.
    const emit = await waitFor(() => {
      const listener = events.listeners.get("mcp-changed");
      if (!listener) throw new Error("mcp-changed listener not registered yet");
      return listener;
    });
    mocks.visuals.getSheet.mockResolvedValueOnce({ ...emptySheet, hair: "silver", updated_at: 2 });
    const reads = mocks.visuals.listImages.mock.calls.length;
    act(() => emit({ payload: { tool: "linetta_set_character_visuals" } }));
    await waitFor(() => expect(screen.getByLabelText("머리")).toHaveValue("silver"));
    expect(mocks.visuals.listImages.mock.calls.length).toBeGreaterThan(reads);
  });

  it("takes in an applied AI change without losing what is being typed", async () => {
    const user = userEvent.setup();
    const item = { id: "i1", op: { op: "update_entity", entity_id: "entity-1", role: "문하생" }, before: { field: "role", value: "", exists: true }, evidence: [], result: {}, status: "pending" };
    mocks.proposals.list.mockResolvedValue({ proposals: [{ purpose: "world_edit", items: [item] }] });
    mocks.proposals.accept.mockResolvedValue({ items: [{ ...item, status: "accepted", result: { applied: "문하생" } }] });
    mocks.entities.get.mockResolvedValue(baseEntity);
    renderSheet({ ai: { blocked: null } });
    await press("요약 추가");
    await user.type(screen.getByLabelText("요약"), "쓰던 글");
    // The AI cannot be asked over unsaved words, but what is waiting can be taken.
    await user.click(screen.getByRole("button", { name: "이 요소를 AI로 고치기" }));
    expect(screen.getByRole("button", { name: "원고 보고 채우기" })).toBeDisabled();
    mocks.entities.get.mockResolvedValue({ ...baseEntity, role: "문하생" });
    mocks.proposals.list.mockResolvedValue({ proposals: [] });
    await user.click(screen.getByRole("button", { name: "반영" }));
    expect(await screen.findByRole("button", { name: "문하생" })).toBeInTheDocument();
    expect(screen.getByLabelText("요약")).toHaveValue("쓰던 글");
  });

  it("has no AI button without an agent", async () => {
    mocks.entities.get.mockResolvedValue(baseEntity);
    renderSheet();
    await screen.findByText("해진");
    expect(screen.queryByRole("button", { name: "이 요소를 AI로 고치기" })).toBeNull();
  });

  it("saves visual fields with the entity", async () => {
    const user = userEvent.setup();
    mocks.entities.get.mockResolvedValue(baseEntity);
    renderSheet();
    await openVisuals();
    await user.type(await screen.findByLabelText("머리"), "검은 머리");
    await user.click(screen.getByRole("button", { name: "저장" }));
    await waitFor(() => expect(mocks.visuals.setSheet).toHaveBeenCalledWith(expect.objectContaining({ entity_id: "entity-1", hair: "검은 머리" })));
  });

  it("leaves an unchanged visual sheet untouched", async () => {
    const user = userEvent.setup();
    mocks.entities.get.mockResolvedValue(baseEntity);
    renderSheet();
    await openVisuals();
    await screen.findByLabelText("머리");
    await press("요약 추가");
    await user.type(screen.getByLabelText("요약"), "문하생");
    await user.click(screen.getByRole("button", { name: "저장" }));
    await waitFor(() => expect(mocks.entities.update).toHaveBeenCalled());
    expect(mocks.visuals.setSheet).not.toHaveBeenCalled();
  });

  it("refuses an oversized reference before uploading", async () => {
    const user = userEvent.setup();
    mocks.entities.get.mockResolvedValue(baseEntity);
    renderSheet();
    await openVisuals();
    await user.upload(await screen.findByLabelText("참조 이미지 추가"), new File([new Uint8Array(5 * 1024 * 1024 + 1)], "large.png", { type: "image/png" }));
    expect(await screen.findByRole("alert")).toHaveTextContent("이미지는 5 MB 이하여야 합니다.");
    expect(mocks.visuals.addImage).not.toHaveBeenCalled();
  });

  it("uploads reference bytes as base64", async () => {
    const user = userEvent.setup();
    mocks.entities.get.mockResolvedValue(baseEntity);
    mocks.visuals.addImage.mockResolvedValue({ id: "i1", mime: "image/png", caption: "", byte_size: 3 });
    mocks.visuals.getImage.mockResolvedValue({ mime: "image/png", data_base64: "YWJj" });
    renderSheet();
    await openVisuals();
    const input = await screen.findByLabelText("참조 이미지 추가");
    await user.upload(input, new File(["abc"], "ref.png", { type: "image/png" }));
    await waitFor(() => expect(mocks.visuals.addImage).toHaveBeenCalledWith({ entity_id: "entity-1", mime: "image/png", caption: "", data_base64: "YWJj" }));
  });

  it("uploads several references at once", async () => {
    const user = userEvent.setup();
    mocks.entities.get.mockResolvedValue(baseEntity);
    mocks.visuals.addImage.mockReset()
      .mockResolvedValueOnce({ id: "i1", mime: "image/png", caption: "", byte_size: 3 })
      .mockResolvedValueOnce({ id: "i2", mime: "image/png", caption: "", byte_size: 3 });
    mocks.visuals.getImage.mockResolvedValue({ mime: "image/png", data_base64: "YWJj" });
    renderSheet();
    await openVisuals();
    await user.upload(await screen.findByLabelText("참조 이미지 추가"), [
      new File(["abc"], "front.png", { type: "image/png" }),
      new File(["abc"], "side.png", { type: "image/png" }),
    ]);
    await waitFor(() => expect(mocks.visuals.addImage).toHaveBeenCalledTimes(2));
    expect(await screen.findByText("2/8")).toBeInTheDocument();
  });

  it("keeps a gallery illustration as a reference", async () => {
    const user = userEvent.setup();
    mocks.entities.get.mockResolvedValue(baseEntity);
    mocks.illustrations.list.mockResolvedValue({ items: [{ id: "pic-1", caption: "1화 아침" }], count: 1, bytes: 3 });
    mocks.illustrations.get.mockResolvedValue({ id: "pic-1", mime: "image/jpeg", data_base64: "anBn", caption: "1화 아침" });
    mocks.visuals.addImage.mockReset().mockResolvedValue({ id: "i3", mime: "image/jpeg", caption: "1화 아침", byte_size: 3 });
    mocks.visuals.getImage.mockResolvedValue({ mime: "image/jpeg", data_base64: "anBn" });
    renderSheet();
    await openVisuals();
    await user.click(await screen.findByRole("button", { name: /갤러리에서 가져오기/ }));
    await user.click(await screen.findByTestId("visual-gallery-pic-1"));
    await waitFor(() => expect(mocks.visuals.addImage).toHaveBeenCalledWith({ entity_id: "entity-1", mime: "image/jpeg", caption: "1화 아침", data_base64: "anBn" }));
    expect(mocks.illustrations.list).toHaveBeenCalledWith("project-1");
    expect(screen.queryByTestId("visual-gallery-pic-1")).toBeNull();
  });

  it("edits aliases in one field, and says whose name a refused one is", async () => {
    const user = userEvent.setup();
    mocks.entities.get.mockResolvedValue({ ...baseEntity, aliases: ["진이"] });
    mocks.entities.update.mockRejectedValueOnce(Object.assign(new Error("taken"), { data: { reason: "entity_name_taken", term: "태오", name: "강태오" } }));
    renderSheet();
    await press("별칭 진이");
    await user.type(screen.getByRole("textbox", { name: "별칭" }), ", 태오,, 진이 ");
    await user.click(screen.getByRole("button", { name: "저장" }));
    expect(await screen.findByText(/'태오'은\(는\) 이미 '강태오'의 이름이나 별칭입니다/)).toBeInTheDocument();
    expect(mocks.entities.update).toHaveBeenCalledWith(expect.objectContaining({ aliases: ["진이", "태오"] }));
    // Nothing was renamed, so neither the name nor the ledger is touched.
    expect(mocks.entities.update.mock.calls[0][0]).not.toHaveProperty("name");
    expect(mocks.ledgerList).not.toHaveBeenCalled();
  });

  it("asks which facts a rename takes along, all picked to begin with", async () => {
    const user = userEvent.setup();
    const fact = (id: string, kind: string, subject: string, body: string) => ({ id, kind, subject, body, status: "open" });
    mocks.entities.get.mockResolvedValue(baseEntity);
    mocks.ledgerList.mockResolvedValue({ parts: [], labels: {}, entries: [
      fact("f1", "number", "해진", "서울"), fact("f2", "knowledge", "해진", "범인을 앎"),
      fact("f3", "promise", "해진", "돌아온다"), fact("f4", "number", "도윤", "부산"),
    ] });
    renderSheet();
    await press("해진");
    await user.type(screen.getByRole("textbox", { name: "이름" }), "우");
    await user.click(screen.getByRole("button", { name: "저장" }));
    expect(await screen.findByText(/사실 2개가 옛 이름 '해진'/)).toBeInTheDocument();
    expect(mocks.entities.update).not.toHaveBeenCalled();
    expect(screen.queryByText("돌아온다")).toBeNull();
    expect(screen.getByRole("checkbox", { name: "모두 선택" })).toBeChecked();
    await user.click(screen.getByRole("checkbox", { name: "범인을 앎" }));
    await user.click(screen.getByRole("button", { name: "저장" }));
    await waitFor(() => expect(mocks.entities.update).toHaveBeenCalledWith(expect.objectContaining({ name: "해진우", rename_facts: ["f1"] })));
  });

  it("renames without asking when the ledger has nothing under the old name", async () => {
    const user = userEvent.setup();
    mocks.entities.get.mockResolvedValue(baseEntity);
    renderSheet();
    await press("해진");
    await user.type(screen.getByRole("textbox", { name: "이름" }), "우");
    await user.click(screen.getByRole("button", { name: "저장" }));
    await waitFor(() => expect(mocks.entities.update).toHaveBeenCalledWith(expect.objectContaining({ name: "해진우", rename_facts: [] })));
  });

  it("saves a character role selected from core-role presets", async () => {
    const user = userEvent.setup();
    mocks.entities.get.mockResolvedValue(baseEntity);

    renderSheet();

    await press("역할 추가");
    await user.click(screen.getByRole("button", { name: "주인공" }));
    await user.click(screen.getByRole("button", { name: "저장" }));

    await waitFor(() => {
      expect(mocks.entities.update).toHaveBeenCalledWith(expect.objectContaining({
        id: "entity-1",
        role: "주인공",
      }));
    });
  });

  it("shows place-stage presets for place entities", async () => {
    const place = { ...baseEntity, kind: "place" as const, name: "폐쇄 도시" };
    mocks.entities.get.mockResolvedValue(place);

    renderSheet();

    await press("역할 추가");
    expect(screen.queryByRole("button", { name: "인물 비주얼 시트" })).not.toBeInTheDocument();
    expect(screen.getByRole("button", { name: "메인무대" })).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "특별한 장소" })).toBeInTheDocument();
  });

  it("types an item's role, with no chips for it, and offers its attributes", async () => {
    const user = userEvent.setup();
    mocks.entities.get.mockResolvedValue({ ...baseEntity, kind: "item" as const, name: "검은 단검" });
    renderSheet();
    await press("역할 추가");
    expect(screen.queryByLabelText("핵심 역할 프리셋")).toBeNull();
    await user.type(screen.getByLabelText("역할"), "유물");
    await press("속성 추가");
    await user.click(screen.getByRole("button", { name: "효과" }));
    await user.click(screen.getByRole("button", { name: "저장" }));
    await waitFor(() => expect(mocks.entities.update).toHaveBeenCalledWith(expect.objectContaining({ role: "유물", attributes: { 효과: "" } })));
  });

  it("offers a character 소속, 직업, 말투 and 나이", async () => {
    mocks.entities.get.mockResolvedValue({ ...baseEntity, attributes: { 말투: "짧다" } });
    renderSheet();
    await press("속성 추가");
    const chips = within(screen.getByLabelText("속성 프리셋")).getAllByRole("button").map((b) => b.textContent);
    expect(chips).toEqual(["소속", "직업", "나이"]);
  });

  describe("reading and editing in place", () => {
    const full = { ...baseEntity, role: "주인공", aliases: ["태오"], summary: "스승을 찾는 문하생", attributes: { 소속: "청운관", 말투: "짧다" } };
    beforeEach(() => { mocks.entities.get.mockResolvedValue(full); });

    it("reads as text, with no field and no save button until one is pressed", async () => {
      const user = userEvent.setup();
      renderSheet();
      await screen.findByRole("button", { name: "스승을 찾는 문하생" });
      expect(screen.queryByRole("textbox")).toBeNull();
      expect(screen.queryByRole("button", { name: "저장" })).toBeNull();
      expect(screen.getByText("별칭 태오")).toBeInTheDocument();
      expect(mocks.visuals.getSheet).not.toHaveBeenCalled();
      await press("소속 청운관".replace(" ", ""));
      expect(screen.getAllByRole("textbox")).toHaveLength(2);
      await user.type(screen.getByLabelText("소속"), " 외문");
      await user.click(screen.getByRole("button", { name: "저장" }));
      await waitFor(() => expect(mocks.entities.update).toHaveBeenCalledWith(expect.objectContaining({ attributes: { 소속: "청운관 외문", 말투: "짧다" } })));
    });

    it("keeps the sheet and what was typed when saving fails", async () => {
      const user = userEvent.setup();
      const onClose = vi.fn();
      mocks.entities.update.mockRejectedValueOnce(new Error("disk full"));
      renderSheet({ onClose });
      await press("주인공");
      await user.type(screen.getByLabelText("역할"), " 1");
      await user.click(screen.getByRole("button", { name: "저장" }));
      expect(await screen.findByText(/disk full/)).toBeInTheDocument();
      // Typed on from the end of what was there.
      expect(screen.getByLabelText("역할")).toHaveValue("주인공 1");
      expect(onClose).not.toHaveBeenCalled();
    });

    it("shows what the ledger says of this person now, by name or alias", async () => {
      mocks.factsAt.mockResolvedValue([
        { id: "f1", subject: "해진", attribute: "위치", body: "흑수성", planted_node_id: "s6" },
        { id: "f2", subject: "태오", attribute: "부상", body: "왼팔" },
        { id: "f3", subject: "아지", attribute: "위치", body: "청운관" },
      ]);
      renderSheet({ currentSceneId: "s9", sceneLabel: (id) => ({ s6: "6화", s9: "9화" })[id] });
      const facts = await screen.findByTestId("entity-facts");
      expect(facts.textContent).toBe("지금 상태 · 9화 기준, 원장에서위치흑수성6화부터부상왼팔");
      expect(mocks.factsAt).toHaveBeenCalledWith("project-1", "s9");
    });
  });

  describe("leaving with something unsaved", () => {
    const friend = { id: "r1", project_id: "project-1", from_id: "entity-1", to_id: "entity-2", label: "동료", notes: "같은 부대", since_node_id: "s3" };
    // One row for each way off the sheet that starts in it.
    const exits: Array<[string, (on: Record<string, ReturnType<typeof vi.fn>>) => ReturnType<typeof vi.fn>, () => Promise<void>]> = [
      ["닫기", (on) => on.onClose, () => press("닫기")],
      ["작품 전체 변경", (on) => on.onContextChange, async () => { await press("더보기"); await press("작품 전체 변경"); }],
      ["등장 씬", (on) => on.onNavigate, () => press("7화")],
      ["관계 시점", (on) => on.onReveal, () => press("3화부터")],
      ["관계 상대", (on) => on.onOpenEntity, () => press("아지")],
    ];

    beforeEach(() => {
      mocks.entities.get.mockImplementation(async (id: string) => (id === "entity-2" ? { ...baseEntity, id, name: "아지" } : baseEntity));
      mocks.entities.scenes.mockResolvedValue([{ node_id: "s7", label: "7화" }]);
      mocks.relationships.listByEntity.mockResolvedValue([friend]);
    });

    const handlers = () => ({ onClose: vi.fn(), onContextChange: vi.fn(), onNavigate: vi.fn(), onReveal: vi.fn(), onOpenEntity: vi.fn() });

    it.each(exits)("asks before %s, stays when declined and goes when confirmed", async (_name, target, exit) => {
      const on = handlers();
      const confirm = vi.fn().mockResolvedValue(false);
      const onDirtyChange = vi.fn();
      renderSheet({ ...on, confirm, onDirtyChange, sceneLabel: () => "3화" });
      await screen.findByRole("button", { name: "아지" });
      await press("요약 추가");
      await userEvent.type(screen.getByLabelText("요약"), "쓰던 글");
      expect(onDirtyChange).toHaveBeenLastCalledWith(true);
      await exit();
      expect(confirm).toHaveBeenCalledWith("저장하지 않은 변경을 버릴까요?");
      expect(target(on)).not.toHaveBeenCalled();
      expect(screen.getByLabelText("요약")).toHaveValue("쓰던 글");
      confirm.mockResolvedValue(true);
      await exit();
      await waitFor(() => expect(target(on)).toHaveBeenCalled());
      expect(onDirtyChange).toHaveBeenLastCalledWith(false);
    });

    it.each(exits)("does not ask before %s when nothing changed", async (_name, target, exit) => {
      const on = handlers();
      const confirm = vi.fn();
      renderSheet({ ...on, confirm, sceneLabel: () => "3화" });
      await screen.findByRole("button", { name: "아지" });
      await exit();
      await waitFor(() => expect(target(on)).toHaveBeenCalled());
      expect(confirm).not.toHaveBeenCalled();
    });

    it("shows a relationship's note", async () => {
      renderSheet();
      expect(await screen.findByText("같은 부대")).toBeInTheDocument();
    });
  });

  it("opens contextual change for the current entity", async () => {
    const user = userEvent.setup();
    const onContextChange = vi.fn();
    mocks.entities.get.mockResolvedValue(baseEntity);

    renderSheet({ onContextChange });

    await press("더보기");
    await user.click(screen.getByRole("button", { name: "작품 전체 변경" }));

    expect(onContextChange).toHaveBeenCalledWith("entity-1");
  });

  it("hides the Linetta Works toggle until this device is connected", async () => {
    mocks.entities.get.mockResolvedValue(baseEntity);
    renderSheet({ onContextChange: vi.fn() });
    await press("더보기");
    await waitFor(() => expect(mocks.publishApi.connectStatus).toHaveBeenCalled());
    expect(screen.queryByTestId("sheet-publish")).toBeNull();
    expect(mocks.publishApi.sheetGet).not.toHaveBeenCalled();
  });

  it("turns publishing on for the sheet when connected", async () => {
    const user = userEvent.setup();
    mocks.entities.get.mockResolvedValue(baseEntity);
    mocks.publishApi.connectStatus.mockResolvedValue({ state: "connected", site_url: "https://works.marvin-42.com" });
    mocks.publishApi.sheetSet.mockResolvedValue({ published: true });
    renderSheet({ onContextChange: vi.fn() });
    await press("더보기");
    const toggle = await screen.findByTestId("sheet-publish-toggle");
    expect(toggle).not.toBeChecked();
    await user.click(toggle);
    await waitFor(() => expect(toggle).toBeChecked());
    expect(mocks.publishApi.sheetSet).toHaveBeenCalledWith("entity-1", true);
    expect(screen.getByTestId("sheet-publish")).toHaveTextContent("시트와 표지 올리기");
  });

  describe("delete", () => {
    const renderSheet = (extra: Partial<ComponentProps<typeof EntitySheet>>) =>
      render(
        <I18nProvider>
          <EntitySheet entityId="entity-1" onClose={vi.fn()} {...extra} />
        </I18nProvider>,
      );

    beforeEach(() => {
      mocks.entities.get.mockResolvedValue(baseEntity);
      mocks.entities.delete.mockReset().mockResolvedValue({ ok: true });
    });

    it("deletes after the writer confirms and reports it", async () => {
      const user = userEvent.setup();
      const confirm = vi.fn().mockResolvedValue(true);
      const onDeleted = vi.fn();
      renderSheet({ confirm, onDeleted });

      await press("더보기");
      await user.click(await screen.findByRole("button", { name: "삭제" }));

      await waitFor(() => expect(mocks.entities.delete).toHaveBeenCalledWith("entity-1"));
      expect(confirm.mock.calls[0][0]).toContain("해진");
      expect(onDeleted).toHaveBeenCalledWith("entity-1");
    });

    it("keeps the record when the writer declines", async () => {
      const user = userEvent.setup();
      const onDeleted = vi.fn();
      renderSheet({ confirm: vi.fn().mockResolvedValue(false), onDeleted });

      await press("더보기");
      await user.click(await screen.findByRole("button", { name: "삭제" }));

      await waitFor(() => expect(mocks.entities.delete).not.toHaveBeenCalled());
      expect(onDeleted).not.toHaveBeenCalled();
    });

    it("offers no delete when the caller has nowhere to go after one", async () => {
      renderSheet({});
      await screen.findByRole("button", { name: "해진" });
      expect(screen.queryByRole("button", { name: "더보기" })).toBeNull();
    });
  });

  describe("relationship history (#386)", () => {
    const ended = { id: "r1", project_id: "project-1", from_id: "entity-1", to_id: "entity-2", label: "동료", notes: "", pair_id: "p1", until_node_id: "s3" };
    const now = { ...ended, id: "r2", label: "적", pair_id: "p2", until_node_id: undefined, since_node_id: "s3", since_quote: "넌 이제 적이야.", supersedes_id: "r1" };

    beforeEach(() => {
      mocks.entities.get.mockImplementation(async (id: string) =>
        id === "entity-2" ? { ...baseEntity, id, name: "아지" } : baseEntity);
      mocks.relationships.listByEntity.mockResolvedValue([ended, now]);
    });

    it("shows what a relationship was and opens the line it changed at", async () => {
      const user = userEvent.setup();
      const onReveal = vi.fn();
      renderSheet({ sceneLabel: (id) => (id === "s3" ? "3화 · 씬 2" : undefined), onReveal });
      const history = await screen.findByTestId("rel-history");
      expect(history.textContent).toBe("동료→적3화 · 씬 2부터");
      expect(mocks.relationships.listByEntity).toHaveBeenCalledWith("entity-1", true);
      await user.click(screen.getByRole("button", { name: "3화 · 씬 2부터" }));
      expect(onReveal).toHaveBeenCalledWith("s3", "넌 이제 적이야.");
    });

    it("records a change from the open scene, both sides of a pair", async () => {
      const user = userEvent.setup();
      mocks.relationships.change.mockResolvedValue([]);
      renderSheet({ currentSceneId: "s9", sceneLabel: () => "9화" });
      await user.click(await screen.findByRole("button", { name: "바뀜" }));
      expect(screen.getByText("9화부터 이렇게 바뀝니다")).toBeTruthy();
      await user.type(screen.getByLabelText("새 관계"), "연인");
      await user.type(screen.getByLabelText("상대 쪽 관계 (비우면 그대로)"), "연인");
      await user.click(screen.getByRole("button", { name: "기록" }));
      expect(mocks.relationships.change).toHaveBeenCalledWith({ id: "r2", at_node_id: "s9", label: "연인", inverse_label: "연인" });
      await waitFor(() => expect(mocks.relationships.listByEntity).toHaveBeenCalledTimes(2));
    });

    it("offers no change without an open scene", async () => {
      renderSheet();
      await screen.findByTestId("rel-history");
      expect(screen.queryByRole("button", { name: "바뀜" })).toBeNull();
    });

    it("deletes the whole relationship in one call, after naming the other side and its steps", async () => {
      const user = userEvent.setup();
      mocks.relationships.delete.mockResolvedValue({ ok: true });
      const confirm = vi.fn().mockResolvedValueOnce(false).mockResolvedValue(true);
      renderSheet({ confirm });
      await screen.findByRole("button", { name: "아지" });
      const remove = within(screen.getByTestId("rel-r2")).getByRole("button", { name: "삭제" });
      await user.click(remove);
      expect(confirm.mock.calls[0][0]).toMatch(/'아지'.*2단계/);
      expect(mocks.relationships.delete).not.toHaveBeenCalled();
      await user.click(remove);
      await waitFor(() => expect(mocks.relationships.delete.mock.calls).toEqual([["r2", true]]));
    });
  });
});
