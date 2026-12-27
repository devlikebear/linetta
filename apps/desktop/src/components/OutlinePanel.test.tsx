import { fireEvent, render, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import type { ComponentProps } from "react";
import { beforeEach, describe, expect, it, vi } from "vitest";
import type { TreeNode } from "../hooks/useFirstLeaf";
import { I18nProvider } from "../lib/i18n";
import { OutlinePanel } from "./OutlinePanel";

const mocks = vi.hoisted(() => ({
  settingsGet: vi.fn(),
}));

vi.mock("../lib/rpc", () => ({
  settings: {
    get: mocks.settingsGet,
  },
}));

const scene: TreeNode = {
  id: "scene-1",
  project_id: "project-1",
  parent_id: "chapter-1",
  ordinal: 0,
  kind: "leaf",
  label: "씬 1",
  title: "첫 만남",
  status: "draft",
  word_count: 10,
  created_at: 1,
  updated_at: 1,
  children: [],
};

const chapter: TreeNode = {
  id: "chapter-1",
  project_id: "project-1",
  ordinal: 0,
  kind: "container",
  label: "1장",
  title: "",
  status: "draft",
  word_count: 0,
  created_at: 1,
  updated_at: 1,
  children: [scene],
};

beforeEach(() => {
  vi.clearAllMocks();
  mocks.settingsGet.mockResolvedValue({ language: "ko" });
});

function renderOutline(props: Partial<ComponentProps<typeof OutlinePanel>> = {}) {
  return render(
    <I18nProvider>
      <OutlinePanel
        tree={[chapter]}
        currentId="scene-1"
        collapsed={false}
        onToggleCollapse={vi.fn()}
        onSelect={vi.fn()}
        {...props}
      />
    </I18nProvider>,
  );
}

describe("OutlinePanel", () => {
  it("opens a popup menu for scene creation actions", async () => {
    const user = userEvent.setup();
    const onCreateScene = vi.fn();
    const onCreateChapter = vi.fn();
    const onCopyText = vi.fn();

    renderOutline({
      onCreateScene,
      onCreateChapter,
      onCopyText,
    });

    fireEvent.contextMenu(screen.getByRole("button", { name: /씬 1/ }));
    await user.click(screen.getByRole("menuitem", { name: "새 씬" }));
    expect(onCreateScene).toHaveBeenCalledWith(scene);

    fireEvent.contextMenu(screen.getByRole("button", { name: /씬 1/ }));
    await user.click(screen.getByRole("menuitem", { name: "새 장" }));
    expect(onCreateChapter).toHaveBeenCalledWith(scene);

    fireEvent.contextMenu(screen.getByRole("button", { name: /씬 1/ }));
    await user.click(screen.getByRole("menuitem", { name: "본문 복사" }));
    expect(onCopyText).toHaveBeenCalledWith(scene);
  });

  it("keeps the popup menu on screen when opened at the right edge", async () => {
    renderOutline({ onCreateScene: vi.fn() });

    fireEvent.contextMenu(screen.getByRole("button", { name: /씬 1/ }), {
      clientX: window.innerWidth + 200,
      clientY: window.innerHeight + 200,
    });

    const menu = await screen.findByRole("menu");
    expect(menu.parentElement).toBe(document.body);
    expect(parseFloat(menu.style.left)).toBeLessThanOrEqual(window.innerWidth - 8);
    expect(parseFloat(menu.style.top)).toBeLessThanOrEqual(window.innerHeight - 8);
  });

  it("renames a node title inline from the popup menu and commits with Enter", async () => {
    const user = userEvent.setup();
    const onRename = vi.fn().mockResolvedValue(undefined);

    renderOutline({ onRename });

    fireEvent.contextMenu(screen.getByRole("button", { name: /씬 1/ }));
    await user.click(screen.getByRole("menuitem", { name: "이름 변경" }));

    const input = screen.getByLabelText("표시 제목");
    expect(input).toHaveValue("첫 만남");
    await user.clear(input);
    await user.type(input, "낯선 동행{Enter}");

    await waitFor(() => expect(onRename).toHaveBeenCalledWith(scene, "낯선 동행"));
  });

  it("cancels inline rename with Escape", async () => {
    const user = userEvent.setup();
    const onRename = vi.fn();

    renderOutline({ onRename });

    fireEvent.contextMenu(screen.getByRole("button", { name: /씬 1/ }));
    await user.click(screen.getByRole("menuitem", { name: "이름 변경" }));
    const input = screen.getByLabelText("표시 제목");
    await user.clear(input);
    await user.type(input, "취소할 제목");
    await user.keyboard("{Escape}");

    expect(onRename).not.toHaveBeenCalled();
    expect(screen.getByText("첫 만남")).toBeInTheDocument();
  });

  it("moves a dragged node before a sibling", () => {
    const onMoveNode = vi.fn();
    const first: TreeNode = { ...scene, parent_id: undefined };
    const second: TreeNode = { ...scene, id: "scene-2", parent_id: undefined, ordinal: 1, label: "씬 2", title: "두 번째" };

    renderOutline({
      tree: [first, second],
      onMoveNode,
    });

    fireEvent.dragStart(screen.getByRole("button", { name: /씬 2/ }), { dataTransfer: { setData: vi.fn(), effectAllowed: "" } });
    fireEvent.dragOver(screen.getByRole("button", { name: /씬 1/ }));
    fireEvent.drop(screen.getByRole("button", { name: /씬 1/ }));

    expect(onMoveNode).toHaveBeenCalledWith(second, null, 0);
  });

  it("moves a dragged node into a container as the last child", () => {
    const onMoveNode = vi.fn();
    const rootScene: TreeNode = { ...scene, id: "root-scene", parent_id: undefined, label: "씬 9", title: "프롤로그" };
    const childScene: TreeNode = { ...scene, id: "child-scene", parent_id: "part-1", label: "씬 1" };
    const part: TreeNode = { ...chapter, id: "part-1", label: "1부", children: [childScene] };

    renderOutline({
      tree: [rootScene, part],
      currentId: "root-scene",
      onMoveNode,
    });

    fireEvent.dragStart(screen.getByRole("button", { name: /씬 9/ }), { dataTransfer: { setData: vi.fn(), effectAllowed: "" } });
    fireEvent.dragOver(screen.getByText("1부"));
    fireEvent.drop(screen.getByText("1부"));

    expect(onMoveNode).toHaveBeenCalledWith(rootScene, "part-1", 1);
  });

  it("opens scene move and delete actions from the popup menu", async () => {
    const user = userEvent.setup();
    const onMoveSceneUp = vi.fn();
    const onMoveSceneDown = vi.fn();
    const onDeleteScene = vi.fn();

    renderOutline({
      onMoveSceneUp,
      onMoveSceneDown,
      onDeleteScene,
    });

    fireEvent.contextMenu(screen.getByRole("button", { name: /씬 1/ }));
    await user.click(screen.getByRole("menuitem", { name: "위로 이동" }));
    expect(onMoveSceneUp).toHaveBeenCalledWith(scene);

    fireEvent.contextMenu(screen.getByRole("button", { name: /씬 1/ }));
    await user.click(screen.getByRole("menuitem", { name: "아래로 이동" }));
    expect(onMoveSceneDown).toHaveBeenCalledWith(scene);

    fireEvent.contextMenu(screen.getByRole("button", { name: /씬 1/ }));
    await user.click(screen.getByRole("menuitem", { name: "삭제" }));
    expect(onDeleteScene).toHaveBeenCalledWith(scene);
  });

  it("shows status dots and changes node status from the popup menu", async () => {
    const user = userEvent.setup();
    const onSetStatus = vi.fn();

    renderOutline({ onSetStatus });

    expect(await screen.findByLabelText("상태: 초고")).toBeInTheDocument();

    fireEvent.contextMenu(screen.getByRole("button", { name: /씬 1/ }));
    await user.click(screen.getByRole("menuitem", { name: "발행" }));

    expect(onSetStatus).toHaveBeenCalledWith(scene, "published");
  });

  it("toggles a scene's flashback mark from the popup menu and badges it", async () => {
    const user = userEvent.setup();
    const onSetFlashback = vi.fn();

    const { rerender } = renderOutline({ onSetFlashback });
    fireEvent.contextMenu(await screen.findByRole("button", { name: /씬 1/ }));
    const toggle = screen.getByRole("menuitemcheckbox", { name: /회상/ });
    expect(toggle).toHaveAttribute("aria-checked", "false");
    await user.click(toggle);
    expect(onSetFlashback).toHaveBeenCalledWith(scene, true);
    expect(screen.queryByText("회상", { selector: ".sc-flashback" })).toBeNull();

    const marked = { ...scene, flashback: true };
    rerender(
      <I18nProvider>
        <OutlinePanel
          tree={[{ ...chapter, children: [marked] }]}
          currentId="scene-1"
          collapsed={false}
          onToggleCollapse={vi.fn()}
          onSelect={vi.fn()}
          onSetFlashback={onSetFlashback}
        />
      </I18nProvider>,
    );
    expect(screen.getByText("회상", { selector: ".sc-flashback" })).toBeInTheDocument();
    fireEvent.contextMenu(screen.getByRole("button", { name: /씬 1/ }));
    await user.click(screen.getByRole("menuitemcheckbox", { name: /회상/ }));
    expect(onSetFlashback).toHaveBeenLastCalledWith(marked, false);

    // A container cannot be a flashback: the engine refuses it, so no menu offers it.
    fireEvent.contextMenu(screen.getByText("1장"));
    expect(screen.queryByRole("menuitemcheckbox", { name: /회상/ })).toBeNull();
  });

  it("opens part and container maintenance actions from the popup menu", async () => {
    const user = userEvent.setup();
    const onCreatePart = vi.fn();
    const onMoveNodeUp = vi.fn();
    const onMoveNodeDown = vi.fn();
    const onDeleteNode = vi.fn();

    renderOutline({
      onCreatePart,
      onMoveNodeUp,
      onMoveNodeDown,
      onDeleteNode,
    });

    fireEvent.contextMenu(screen.getByText("1장"));
    await user.click(screen.getByRole("menuitem", { name: "새 부" }));
    expect(onCreatePart).toHaveBeenCalledWith(chapter);

    fireEvent.contextMenu(screen.getByText("1장"));
    await user.click(screen.getByRole("menuitem", { name: "위로 이동" }));
    expect(onMoveNodeUp).toHaveBeenCalledWith(chapter);

    fireEvent.contextMenu(screen.getByText("1장"));
    await user.click(screen.getByRole("menuitem", { name: "아래로 이동" }));
    expect(onMoveNodeDown).toHaveBeenCalledWith(chapter);

    fireEvent.contextMenu(screen.getByText("1장"));
    await user.click(screen.getByRole("menuitem", { name: "삭제" }));
    expect(onDeleteNode).toHaveBeenCalledWith(chapter);
  });

  it("checks outline issues and offers automatic repair", async () => {
    const user = userEvent.setup();
    const onRepairOutline = vi.fn();
    const onUndoRepairOutline = vi.fn();
    const duplicate: TreeNode = { ...scene, id: "scene-2", ordinal: 1, label: "씬 1" };
    const emptyChapter: TreeNode = { ...chapter, id: "chapter-empty", ordinal: 1, label: "1장", children: [] };
    const directScene: TreeNode = { ...scene, id: "scene-direct", parent_id: "part-1", ordinal: 0, label: "씬 2" };
    const part: TreeNode = { ...chapter, id: "part-1", label: "1부", children: [directScene] };

    renderOutline({
      tree: [{ ...chapter, children: [scene, duplicate] }, emptyChapter, part],
      onRepairOutline,
      onUndoRepairOutline,
      canUndoRepair: true,
    });

    await user.click(screen.getByRole("button", { name: "아웃라인 점검" }));

    expect(screen.getByText("점검 결과")).toBeInTheDocument();
    expect(screen.getAllByText(/같은 단계에 중복된 이름/).length).toBeGreaterThan(0);
    expect(screen.getByText(/빈 장 또는 부/)).toBeInTheDocument();
    expect(screen.getAllByText(/장 밖에 있는 씬/).length).toBeGreaterThan(0);

    await user.click(screen.getByRole("button", { name: "자동 정리" }));
    expect(onRepairOutline).toHaveBeenCalledOnce();

    await user.click(screen.getByRole("button", { name: "마지막 정리 되돌리기" }));
    expect(onUndoRepairOutline).toHaveBeenCalledOnce();
  });

  it("does not flag a top-level part title containing 장 as a root chapter but suggests label cleanup", async () => {
    const user = userEvent.setup();
    const expansionScene: TreeNode = { ...scene, id: "scene-expansion", parent_id: "chapter-expansion" };
    const expansionChapter: TreeNode = {
      ...chapter,
      id: "chapter-expansion",
      parent_id: "part-expansion",
      label: "1장 - 경계의 틈",
      children: [expansionScene],
    };
    const expansionPart: TreeNode = {
      ...chapter,
      id: "part-expansion",
      parent_id: undefined,
      label: "확장된 동화성",
      title: "두 번째 부",
      children: [expansionChapter],
    };

    renderOutline({ tree: [expansionPart], onRepairOutline: vi.fn() });

    await user.click(screen.getByRole("button", { name: "아웃라인 점검" }));

    expect(screen.queryByText(/부 밖에 있는 장: 확장된 동화성/)).not.toBeInTheDocument();
    expect(screen.getByText(/번호\/표시제목 정리 필요: 확장된 동화성/)).toBeInTheDocument();
    expect(screen.queryByText("문제 없음")).not.toBeInTheDocument();
  });

  it("flags a part-like container nested under another part", async () => {
    const user = userEvent.setup();
    const nestedChapter: TreeNode = {
      ...chapter,
      id: "chapter-nested",
      parent_id: "part-nested",
      label: "1장 - 멈춰버린 약속",
      children: [],
    };
    const nestedPart: TreeNode = {
      ...chapter,
      id: "part-nested",
      parent_id: "part-root",
      label: "개별성의 경계선 2차 - 2027, AGI와 자아의 재정의",
      children: [nestedChapter],
    };
    const rootPart: TreeNode = {
      ...chapter,
      id: "part-root",
      label: "개별성의 경계선",
      children: [nestedPart],
    };

    renderOutline({ tree: [rootPart], onRepairOutline: vi.fn() });

    await user.click(screen.getByRole("button", { name: "아웃라인 점검" }));

    expect(screen.getByText(/다른 부\/장 안에 들어간 부/)).toBeInTheDocument();
  });

  it("flags chapter containers nested inside another chapter", async () => {
    const user = userEvent.setup();
    const nestedChapter: TreeNode = {
      ...chapter,
      id: "chapter-nested",
      parent_id: "chapter-wrapper",
      label: "1장 - 경계의 틈",
      children: [],
    };
    const wrapper: TreeNode = {
      ...chapter,
      id: "chapter-wrapper",
      parent_id: "part-root",
      label: "1장",
      children: [nestedChapter],
    };
    const rootPart: TreeNode = {
      ...chapter,
      id: "part-root",
      label: "개별성의 경계선",
      children: [wrapper],
    };

    renderOutline({ tree: [rootPart], onRepairOutline: vi.fn() });

    await user.click(screen.getByRole("button", { name: "아웃라인 점검" }));

    expect(screen.getByText(/장 안에 들어간 장\/부/)).toBeInTheDocument();
  });

  it("flags structural markers saved as empty scene rows", async () => {
    const user = userEvent.setup();
    const chapterMarker: TreeNode = {
      ...scene,
      id: "chapter-marker",
      parent_id: "chapter-wrapper",
      label: "1장 - 경계의 틈",
      title: "",
      word_count: 0,
    };
    const partMarker: TreeNode = {
      ...scene,
      id: "part-marker",
      parent_id: "chapter-wrapper",
      label: "개별성의 경계선 2차 - 2027, AGI와 자아의 재정의",
      title: "",
      word_count: 0,
    };
    const nextChapterMarker: TreeNode = {
      ...scene,
      id: "next-chapter-marker",
      parent_id: "chapter-wrapper",
      label: "1장 - 멈춰버린 약속",
      title: "",
      word_count: 0,
    };
    const wrapper: TreeNode = {
      ...chapter,
      id: "chapter-wrapper",
      parent_id: "part-root",
      label: "1장",
      children: [scene, chapterMarker, partMarker, nextChapterMarker],
    };
    const rootPart: TreeNode = {
      ...chapter,
      id: "part-root",
      label: "개별성의 경계선",
      children: [wrapper],
    };

    renderOutline({ tree: [rootPart], onRepairOutline: vi.fn() });

    await user.click(screen.getByRole("button", { name: "아웃라인 점검" }));

    expect(screen.getAllByText(/씬으로 저장된 장/).length).toBeGreaterThan(0);
    expect(screen.getByText(/씬으로 저장된 부 후보/)).toBeInTheDocument();
  });

  it("lets writers switch the doctor to the web novel outline preset", async () => {
    const user = userEvent.setup();
    const onOutlinePresetChange = vi.fn();
    const episode = {
      ...chapter,
      id: "episode-root",
      label: "1화 - 경계의 틈",
      children: [scene],
    };

    renderOutline({
      tree: [episode],
      outlinePresetId: "webnovel",
      onOutlinePresetChange,
      onRepairOutline: vi.fn(),
    });

    await user.click(screen.getByRole("button", { name: "아웃라인 점검" }));

    expect(screen.getByLabelText("아웃라인 구조")).toHaveValue("webnovel");
    expect(screen.getByText(/권 밖에 있는 화: 1화 - 경계의 틈/)).toBeInTheDocument();
    await user.selectOptions(screen.getByLabelText("아웃라인 구조"), "novel");
    expect(onOutlinePresetChange).toHaveBeenCalledWith("novel");
  });

  it("accepts direct leaf episodes under an arc for the web novel preset", async () => {
    const user = userEvent.setup();
    const episode: TreeNode = {
      ...scene,
      id: "episode-leaf",
      parent_id: "arc",
      label: "1화",
      title: "경계의 틈",
      word_count: 1200,
    };
    const arc: TreeNode = {
      ...chapter,
      id: "arc",
      label: "1권",
      children: [episode],
    };

    renderOutline({
      tree: [arc],
      outlinePresetId: "webnovel",
      onRepairOutline: vi.fn(),
    });

    await user.click(screen.getByRole("button", { name: "아웃라인 점검" }));

    expect(screen.getByText("문제 없음")).toBeInTheDocument();
    expect(screen.queryByText(/화 밖에 있는 씬/)).not.toBeInTheDocument();
    expect(screen.queryByText(/씬으로 저장된 화/)).not.toBeInTheDocument();
  });

  it("labels the web novel chapter creation action as 새 화", async () => {
    const user = userEvent.setup();
    const onCreateChapter = vi.fn();
    const episode: TreeNode = {
      ...scene,
      id: "episode-leaf",
      parent_id: "arc",
      label: "1화",
      word_count: 1200,
    };
    const arc: TreeNode = {
      ...chapter,
      id: "arc",
      label: "1권",
      children: [episode],
    };

    renderOutline({
      tree: [arc],
      currentId: "episode-leaf",
      outlinePresetId: "webnovel",
      onCreateChapter,
    });

    fireEvent.contextMenu(screen.getByRole("button", { name: /1화/ }));
    await user.click(screen.getByRole("menuitem", { name: "새 화" }));

    expect(onCreateChapter).toHaveBeenCalledWith(episode);
  });

  it("shows episode progress for web novel chapter containers only", () => {
    const episode: TreeNode = {
      ...chapter,
      id: "episode-1",
      parent_id: "part-1",
      label: "1화",
      children: [
        { ...scene, id: "scene-a", parent_id: "episode-1", word_count: 1200 },
        { ...scene, id: "scene-b", parent_id: "episode-1", word_count: 300 },
      ],
    };
    const part: TreeNode = {
      ...chapter,
      id: "part-1",
      label: "1권",
      children: [episode],
    };

    const { rerender } = render(
      <I18nProvider>
        <OutlinePanel
          tree={[part]}
          currentId="scene-a"
          collapsed={false}
          onToggleCollapse={vi.fn()}
          onSelect={vi.fn()}
          outlinePresetId="webnovel"
          episodeCharTarget={1500}
        />
      </I18nProvider>,
    );

    expect(screen.getByText("1,500 / 1,500")).toBeInTheDocument();
    expect(document.querySelector(".episode-meter-fill.is-complete")).toBeInTheDocument();

    rerender(
      <I18nProvider>
        <OutlinePanel
          tree={[part]}
          currentId="scene-a"
          collapsed={false}
          onToggleCollapse={vi.fn()}
          onSelect={vi.fn()}
          outlinePresetId="novel"
          episodeCharTarget={1500}
        />
      </I18nProvider>,
    );

    expect(screen.queryByText("1,500 / 1,500")).not.toBeInTheDocument();
  });

  it("shows episode progress for direct leaf episodes under an arc", () => {
    const episode: TreeNode = {
      ...scene,
      id: "episode-leaf",
      parent_id: "arc-1",
      label: "1화",
      title: "경계의 틈",
      word_count: 2500,
    };
    const arc: TreeNode = {
      ...chapter,
      id: "arc-1",
      label: "1권",
      children: [episode],
    };

    renderOutline({
      tree: [arc],
      currentId: "episode-leaf",
      outlinePresetId: "webnovel",
      episodeCharTarget: 5000,
    });

    expect(screen.getByText("2,500 / 5,000")).toBeInTheDocument();
    expect(document.querySelector(".episode-meter-fill.is-complete")).not.toBeInTheDocument();
  });

  it("marks episodes under the work's minimum with how far short they are, and ones past the maximum quietly", () => {
    const leafEpisode = (id: string, label: string, chars: number): TreeNode => ({
      ...scene,
      id,
      parent_id: "arc-1",
      label,
      word_count: chars,
    });
    const arc: TreeNode = {
      ...chapter,
      id: "arc-1",
      label: "1권",
      children: [leafEpisode("ep-1", "1화", 3925), leafEpisode("ep-2", "2화", 5000), leafEpisode("ep-3", "3화", 5820)],
    };

    renderOutline({
      tree: [arc],
      currentId: "ep-1",
      outlinePresetId: "webnovel",
      episodeCharTarget: 5300,
      episodeCharMin: 5000,
      episodeCharMax: 5500,
    });

    const states = [...document.querySelectorAll<HTMLElement>(".episode-progress")].map((el) => el.dataset.lengthState);
    expect(states).toEqual(["short", "ok", "long"]);
    expect(screen.getByText("−1,075")).toBeInTheDocument();
    expect(screen.getByText("+320")).toBeInTheDocument();
    expect(screen.getByTitle("최소 5,000자까지 1,075자 모자람")).toBeInTheDocument();
    expect(document.querySelectorAll(".episode-meter-fill.is-short")).toHaveLength(1);
    expect(document.querySelectorAll(".episode-meter-fill.is-complete")).toHaveLength(1);
    expect(document.querySelectorAll(".episode-meter-fill.is-long")).toHaveLength(1);
  });

  it("keeps the plain word count on scene leaves inside an episode", () => {
    const episode: TreeNode = {
      ...chapter,
      id: "episode-1",
      parent_id: "part-1",
      label: "1화",
      children: [{ ...scene, id: "scene-a", parent_id: "episode-1", word_count: 1200 }],
    };
    const part: TreeNode = {
      ...chapter,
      id: "part-1",
      label: "1권",
      children: [episode],
    };

    renderOutline({
      tree: [part],
      currentId: "scene-a",
      outlinePresetId: "webnovel",
      episodeCharTarget: 5000,
    });

    expect(screen.getByTitle("1,200")).toBeInTheDocument();
    expect(screen.getByText("1,200 / 5,000")).toBeInTheDocument();
    expect(screen.queryAllByText(/\/ 5,000/)).toHaveLength(1);
  });

  it("renders the outline chrome and menu actions in English when selected", async () => {
    const user = userEvent.setup();
    const onRename = vi.fn().mockResolvedValue(undefined);
    mocks.settingsGet.mockResolvedValue({ language: "en" });

    renderOutline({ onRename });

    expect(await screen.findByText("Outline")).toBeInTheDocument();
    expect(screen.getByRole("button", { name: /Scene 1/ })).toBeInTheDocument();
    expect(screen.getByText("Chapter 1")).toBeInTheDocument();
    fireEvent.contextMenu(screen.getByRole("button", { name: /Scene 1/ }));
    await user.click(await screen.findByRole("menuitem", { name: "Rename" }));
    const input = screen.getByLabelText("Display title");
    await user.clear(input);
    await user.type(input, "First meeting{Enter}");

    await waitFor(() => expect(onRename).toHaveBeenCalledWith(scene, "First meeting"));
  });

  it("marks an episode's Linetta Works state and leaves unpublished ones bare", () => {
    renderOutline({
      publishStates: new Map([
        ["scene-1", "modified" as const],
        ["chapter-1", "unpublished" as const],
      ]),
    });
    expect(screen.getByTestId("outline-publish-scene-1")).toHaveTextContent("수정됨");
    expect(screen.queryByTestId("outline-publish-chapter-1")).not.toBeInTheDocument();
  });

  it("shows no publishing marks at all without a status", () => {
    renderOutline();
    expect(screen.queryByTestId("outline-publish-scene-1")).not.toBeInTheDocument();
  });

  it("offers publishing from a scene, but not from a top-level container holding episodes", async () => {
    const user = userEvent.setup();
    const onPublish = vi.fn();
    renderOutline({ onPublish });

    fireEvent.contextMenu(screen.getByRole("button", { name: /씬 1/ }));
    await user.click(screen.getByTestId("outline-menu-publish"));
    expect(onPublish).toHaveBeenCalledWith(scene);

    fireEvent.contextMenu(screen.getByText("1장"));
    expect(screen.queryByTestId("outline-menu-publish")).not.toBeInTheDocument();
  });
});
