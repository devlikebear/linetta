import { act, cleanup, fireEvent, render, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import type { ComponentProps } from "react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import type { NodeRow, Project } from "../lib/types";
import { I18nProvider } from "../lib/i18n";
import { projects } from "../lib/rpc";
import { ContextPanel } from "./ContextPanel";

// The continuity badge (story-assist Phase 2) mounts useEngineEvent for its
// mcp-changed refresh, same as CanonPanel/StyleSection — this stands in for
// Tauri's event bus the same way their test files do.
const events = vi.hoisted(() => ({ listeners: new Map<string, (event: { payload: unknown }) => void>() }));
vi.mock("@tauri-apps/api/event", () => ({
  listen: (name: string, listener: (event: { payload: unknown }) => void) => {
    events.listeners.set(name, listener);
    return Promise.resolve(() => events.listeners.delete(name));
  },
}));

const mocks = vi.hoisted(() => ({
  settingsGet: vi.fn(),
  settingsSet: vi.fn(),
  projectsUpdate: vi.fn(),
  projectsList: vi.fn(),
  projectsRewriteSynopsis: vi.fn(),
  projectsClearSynopsis: vi.fn(),
  continuityOpenCounts: vi.fn(),
}));

vi.mock("../lib/rpc", () => ({
  settings: {
    get: mocks.settingsGet,
    set: mocks.settingsSet,
  },
  projects: {
    update: mocks.projectsUpdate,
    list: mocks.projectsList,
    rewriteSynopsis: mocks.projectsRewriteSynopsis,
    clearSynopsis: mocks.projectsClearSynopsis,
  },
  // story-assist Phase 2: the open-observation badge's one RPC call.
  continuity: {
    openCounts: mocks.continuityOpenCounts,
  },
}));

vi.mock("./PlotPanel", () => ({
  PlotPanel: () => <div data-testid="plot-panel" />,
}));

vi.mock("./StatsSection", () => ({
  StatsSection: () => <div data-testid="stats-section" />,
}));

vi.mock("./ManuscriptPages", () => ({
  ManuscriptPages: ({ projectId }: { projectId: string }) => <div data-testid="manuscript-pages" data-project-id={projectId} />,
}));

vi.mock("./DirectionSection", () => ({
  DirectionSection: ({
    projectId, nodeId, collapsed, onToggleCollapsed,
  }: { projectId: string; nodeId?: string; collapsed?: boolean; onToggleCollapsed?: (c: boolean) => void }) => (
    <div data-testid="direction-section" data-project-id={projectId} data-node-id={nodeId} data-collapsed={String(collapsed)}>
      <button type="button" onClick={() => onToggleCollapsed?.(!collapsed)}>toggle-direction</button>
    </div>
  ),
}));

afterEach(() => {
  vi.useRealTimers();
  vi.clearAllMocks();
});

beforeEach(() => {
  window.localStorage.clear();
  mocks.settingsGet.mockResolvedValue({ language: "ko" });
  mocks.continuityOpenCounts.mockResolvedValue({ counts: {} });
});

const project: Project = {
  id: "project-1",
  title: "처음 제목",
  genres: ["판타지"],
  length_target: "novel",
  default_pov: "third_limited",
  style_notes: "",
  outline: "",
  outline_preset: "novel",
  episode_char_target: 5000,
  synopsis: "",
  word_count: 0,
  last_opened_node_id: "scene-1",
  created_at: 1,
  updated_at: 1,
};

const node: NodeRow = {
  id: "scene-1",
  project_id: "project-1",
  ordinal: 0,
  kind: "leaf",
  label: "씬 1",
  title: "",
  status: "draft",
  word_count: 0,
  created_at: 1,
  updated_at: 1,
};

function cleanupAndRender(props: Partial<ComponentProps<typeof ContextPanel>>) {
  cleanup();
  return renderContextPanel(props);
}

function renderContextPanel(props: Partial<ComponentProps<typeof ContextPanel>> = {}) {
  return render(
    <I18nProvider>
      <ContextPanel
        project={project}
        node={node}
        charCount={0}
        typewriter={false}
        onToggleTypewriter={vi.fn()}
        saveStatus={{ kind: "idle" }}
        mentionedEntities={[]}
        onMentionClick={vi.fn()}
        onOpenThread={vi.fn()}
        {...props}
      />
    </I18nProvider>,
  );
}

/** The work's records are on the second tab. */
function openWorkTab() {
  fireEvent.click(screen.getByRole("tab", { name: /^(작품|Work)$/ }));
}

/** The episode length rules sit closed at the end of it. */
function openLengthSettings() {
  openWorkTab();
  (screen.getByTestId("length-settings") as HTMLDetailsElement).open = true;
}

describe("ContextPanel", () => {
  const webnovel: Project = { ...project, outline_preset: "webnovel" };
  const saved = { id: "mine", name: "내 공모전", char_count_basis: "without_spaces" as const, episode_char_target: 3500 };

  it("shows manuscript sheets on a work that is not a web novel, and not on a web novel", () => {
    renderContextPanel();
    expect(screen.getByTestId("manuscript-pages").getAttribute("data-project-id")).toBe("project-1");
    cleanupAndRender({ project: webnovel });
    expect(screen.queryByTestId("manuscript-pages")).toBeNull();
  });

  it("offers length presets only on a webnovel work", () => {
    renderContextPanel();
    expect(screen.queryByTestId("char-count-preset")).toBeNull();
  });

  it("applies a length preset's basis and episode target in one update", async () => {
    const applied = { ...webnovel, char_count_basis: "without_spaces" as const, episode_char_target: 4000 };
    mocks.projectsUpdate.mockResolvedValueOnce(applied);
    const onProjectChanged = vi.fn();
    renderContextPanel({ project: webnovel, onProjectChanged });
    openLengthSettings();

    const select = screen.getByTestId("char-count-preset-select") as HTMLSelectElement;
    expect(select.value).toBe("builtin:standard-with-spaces");
    await userEvent.selectOptions(select, "builtin:standard-without-spaces");

    await waitFor(() => expect(onProjectChanged).toHaveBeenCalledWith(applied));
    expect(mocks.projectsUpdate).toHaveBeenCalledWith({
      id: webnovel.id,
      char_count_basis: "without_spaces",
      episode_char_target: 4000,
      episode_char_min: 0,
      episode_char_max: 0,
    });
  });

  it("names a minimum preset by its floor and applies its bounds with it", async () => {
    const applied = { ...webnovel, episode_char_min: 5000, episode_char_target: 5300 };
    mocks.projectsUpdate.mockResolvedValueOnce(applied);
    renderContextPanel({ project: webnovel });
    openLengthSettings();

    expect(screen.getByRole("option", { name: "최소 회차 · 공백 포함 5,000자 이상" })).toBeTruthy();
    await userEvent.selectOptions(screen.getByTestId("char-count-preset-select"), "builtin:minimum-with-spaces");

    await waitFor(() =>
      expect(mocks.projectsUpdate).toHaveBeenCalledWith({
        id: webnovel.id,
        char_count_basis: "with_spaces",
        episode_char_target: 5300,
        episode_char_min: 5000,
        episode_char_max: 0,
      }),
    );
  });

  it("saves an episode minimum and clears it when emptied", async () => {
    const ruled = { ...webnovel, episode_char_min: 5000, episode_char_target: 5300 };
    mocks.projectsUpdate.mockResolvedValue(ruled);
    renderContextPanel({ project: { ...webnovel, episode_char_target: 5300 } });
    openLengthSettings();

    const min = screen.getByRole("textbox", { name: "최소" });
    expect((min as HTMLInputElement).value).toBe("");
    await userEvent.type(min, "5,000{Enter}");
    await waitFor(() => expect(mocks.projectsUpdate).toHaveBeenCalledWith({ id: webnovel.id, episode_char_min: 5000 }));

    cleanupAndRender({ project: ruled });
    openLengthSettings();
    const filled = screen.getByRole("textbox", { name: "최소" }) as HTMLInputElement;
    expect(filled.value).toBe("5000");
    await userEvent.clear(filled);
    await userEvent.type(filled, "{Enter}");
    await waitFor(() => expect(mocks.projectsUpdate).toHaveBeenLastCalledWith({ id: webnovel.id, episode_char_min: 0 }));
  });

  it("refuses bounds that leave the target outside them, without asking the engine", async () => {
    renderContextPanel({ project: { ...webnovel, episode_char_target: 5000 } });
    openLengthSettings();

    const max = screen.getByRole("textbox", { name: "최대" }) as HTMLInputElement;
    await userEvent.type(max, "4000{Enter}");

    expect(await screen.findByText("최소 ≤ 회차 목표 ≤ 최대가 되도록 넣어 주세요.")).toBeTruthy();
    expect(mocks.projectsUpdate).not.toHaveBeenCalled();
    expect(max.value).toBe("");
  });

  it("shows a hand-set rule as custom and lists the writer's saved presets", async () => {
    mocks.settingsGet.mockResolvedValue({ language: "ko", char_count_presets: [saved] });
    renderContextPanel({ project: { ...webnovel, char_count_basis: "without_spaces", episode_char_target: 3500 } });
    openLengthSettings();

    const select = screen.getByTestId("char-count-preset-select") as HTMLSelectElement;
    await waitFor(() => expect(select.value).toBe("user:mine"));
    expect(screen.getByRole("option", { name: "내 공모전 · 공백 제외 3,500자" })).toBeTruthy();
    cleanupAndRender({ project: { ...webnovel, episode_char_target: 4321 } });
    openLengthSettings();
    await waitFor(() => expect((screen.getByTestId("char-count-preset-select") as HTMLSelectElement).value).toBe(""));
  });

  it("saves the work's current rule as a named preset in the app settings", async () => {
    mocks.settingsSet.mockImplementation(async (patch: { char_count_presets: unknown[] }) => ({
      language: "ko",
      char_count_presets: patch.char_count_presets,
    }));
    renderContextPanel({ project: { ...webnovel, char_count_basis: "without_spaces", episode_char_target: 3500 } });
    openLengthSettings();

    await userEvent.click(screen.getByTestId("char-count-preset-save"));
    await userEvent.type(screen.getByTestId("char-count-preset-name"), "  내 공모전 ");
    await userEvent.click(screen.getByRole("button", { name: "저장" }));

    await waitFor(() => expect(mocks.settingsSet).toHaveBeenCalledTimes(1));
    const stored = mocks.settingsSet.mock.calls[0][0].char_count_presets;
    expect(stored).toEqual([
      expect.objectContaining({ name: "내 공모전", char_count_basis: "without_spaces", episode_char_target: 3500 }),
    ]);
    await waitFor(() =>
      expect((screen.getByTestId("char-count-preset-select") as HTMLSelectElement).value).toBe(`user:${stored[0].id}`),
    );
    expect(screen.queryByTestId("char-count-preset-name")).toBeNull();
  });

  it("deletes the saved preset the work matches", async () => {
    mocks.settingsGet.mockResolvedValue({ language: "ko", char_count_presets: [saved] });
    mocks.settingsSet.mockResolvedValue({ language: "ko", char_count_presets: [] });
    renderContextPanel({ project: { ...webnovel, char_count_basis: "without_spaces", episode_char_target: 3500 } });
    openLengthSettings();

    await userEvent.click(await screen.findByTestId("char-count-preset-delete"));

    await waitFor(() => expect(mocks.settingsSet).toHaveBeenCalledWith({ char_count_presets: [] }));
    await waitFor(() => expect(screen.queryByTestId("char-count-preset-delete")).toBeNull());
    expect((screen.getByTestId("char-count-preset-select") as HTMLSelectElement).value).toBe("");
  });

  it("keeps the name field open and says so when saving a preset fails", async () => {
    mocks.settingsSet.mockRejectedValue(new Error("disk full"));
    renderContextPanel({ project: webnovel });
    openLengthSettings();

    await userEvent.click(screen.getByTestId("char-count-preset-save"));
    await userEvent.type(screen.getByTestId("char-count-preset-name"), "연재처");
    await userEvent.click(screen.getByRole("button", { name: "저장" }));

    expect(await screen.findByRole("alert")).toBeTruthy();
    expect(screen.getByTestId("char-count-preset-name")).toBeTruthy();
  });

  it("switches the work's character count basis and hands the recounted work back", async () => {
    const recounted = { ...project, char_count_basis: "without_spaces" as const, word_count: 3 };
    mocks.projectsUpdate.mockResolvedValueOnce(recounted);
    const onProjectChanged = vi.fn();
    renderContextPanel({ onProjectChanged });
    openLengthSettings();

    const select = screen.getByTestId("char-count-basis") as HTMLSelectElement;
    expect(select.value).toBe("with_spaces");
    await userEvent.selectOptions(select, "without_spaces");

    await waitFor(() => expect(onProjectChanged).toHaveBeenCalledWith(recounted));
    expect(mocks.projectsUpdate).toHaveBeenCalledWith({ id: project.id, char_count_basis: "without_spaces" });
  });

  it("places the writer's direction section before the scene plan, wired to the open project and scene", async () => {
    renderContextPanel();
    const section = await screen.findByTestId("direction-section");
    expect(section).toHaveAttribute("data-project-id", "project-1");
    expect(section).toHaveAttribute("data-node-id", "scene-1");

    const plan = screen.getByRole("heading", { name: "이 씬의 계획" });
    expect(section.compareDocumentPosition(plan) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy();
  });

  it("persists the direction section's collapse state to localStorage and restores it on remount", async () => {
    const { unmount } = renderContextPanel();
    const section = await screen.findByTestId("direction-section");
    expect(section).toHaveAttribute("data-collapsed", "true");

    fireEvent.click(screen.getByRole("button", { name: "toggle-direction" }));
    await waitFor(() => expect(window.localStorage.getItem("linetta:direction:collapsed")).toBe("0"));
    unmount();

    renderContextPanel();
    expect(await screen.findByTestId("direction-section")).toHaveAttribute("data-collapsed", "false");
  });

  it("shows and saves project overview and synopsis as separate fields", async () => {
    vi.useFakeTimers();
    const onProjectChanged = vi.fn();
    vi.mocked(projects.update)
      .mockResolvedValueOnce({ ...project, outline: "새 개요", synopsis: "기존 시놉시스" })
      .mockResolvedValueOnce({ ...project, outline: "새 개요", synopsis: "새 시놉시스" });

    renderContextPanel({
      project: { ...project, outline: "기존 개요", synopsis: "기존 시놉시스" },
      onProjectChanged,
    });
    openWorkTab();

    fireEvent.click(screen.getByRole("button", { name: "작품 개요 편집" }));
    const overview = screen.getByRole("textbox", { name: "작품 개요" });
    expect(overview).toHaveValue("기존 개요");

    fireEvent.change(overview, { target: { value: "새 개요" } });
    await act(async () => {
      vi.advanceTimersByTime(650);
      await Promise.resolve();
    });
    expect(projects.update).toHaveBeenCalledWith({ id: "project-1", outline: "새 개요" });

    fireEvent.click(screen.getByRole("button", { name: "작품 시놉시스 편집" }));
    const synopsis = screen.getByRole("textbox", { name: "작품 시놉시스" });
    expect(synopsis).toHaveValue("기존 시놉시스");
    fireEvent.change(synopsis, { target: { value: "새 시놉시스" } });
    await act(async () => {
      vi.advanceTimersByTime(650);
      await Promise.resolve();
    });
    expect(projects.update).toHaveBeenCalledWith({ id: "project-1", synopsis: "새 시놉시스" });
    expect(onProjectChanged).toHaveBeenLastCalledWith({ ...project, outline: "새 개요", synopsis: "새 시놉시스" });
  });

  it("clears the project synopsis from the sidebar", async () => {
    const user = userEvent.setup();
    const onProjectChanged = vi.fn();
    vi.mocked(projects.clearSynopsis).mockResolvedValue({ ...project, synopsis: "" });

    renderContextPanel({
      project: { ...project, synopsis: "기존 시놉시스" },
      onProjectChanged,
    });
    openWorkTab();

    // Rewriting needs the writer's provider, so with AI summaries off (the
    // default) there is no button for it. Clearing never needed one.
    expect(screen.queryByRole("button", { name: "재작성" })).toBeNull();

    await user.click(screen.getByRole("button", { name: "클리어" }));
    await waitFor(() => {
      expect(projects.clearSynopsis).toHaveBeenCalledWith("project-1");
    });
    expect(screen.getByLabelText("작품 시놉시스")).toHaveValue("");
  });

  // #135: with AI summaries on, the provider can rewrite the synopsis. A
  // synopsis the writer already has is not kept, so that asks first.
  it("rewrites the synopsis with the provider once AI summaries are on, asking before it replaces one", async () => {
    mocks.settingsGet.mockResolvedValue({ language: "ko", summarizer_provider_enabled: true });
    const user = userEvent.setup();
    const onProjectChanged = vi.fn();
    vi.mocked(projects.rewriteSynopsis).mockResolvedValue({ ...project, synopsis: "새로 쓴 시놉시스" });

    renderContextPanel({ project: { ...project, synopsis: "내가 쓴 시놉시스" }, onProjectChanged });
    openWorkTab();

    await user.click(await screen.findByTestId("synopsis-rewrite"));
    expect(projects.rewriteSynopsis).not.toHaveBeenCalled();
    expect(screen.getByTestId("synopsis-rewrite-confirm")).toBeInTheDocument();

    await user.click(screen.getByTestId("synopsis-rewrite-go"));
    await waitFor(() => expect(projects.rewriteSynopsis).toHaveBeenCalledWith("project-1"));
    expect(screen.getByText("새로 쓴 시놉시스")).toBeInTheDocument();
    expect(onProjectChanged).toHaveBeenLastCalledWith({ ...project, synopsis: "새로 쓴 시놉시스" });
  });

  it("says why when the provider cannot rewrite the synopsis", async () => {
    mocks.settingsGet.mockResolvedValue({ language: "ko", summarizer_provider_enabled: true });
    const user = userEvent.setup();
    vi.mocked(projects.rewriteSynopsis).mockRejectedValue({ code: -32602, message: "nothing", data: { reason: "synopsis_nothing_to_summarize" } });

    renderContextPanel({ project: { ...project, synopsis: "" } });
    openWorkTab();

    await user.click(await screen.findByTestId("synopsis-rewrite"));
    expect(await screen.findByRole("alert")).toHaveTextContent("아직 시놉시스를 쓸 요약이 없습니다");
  });

  it("lets web novel projects edit the episode character target", async () => {
    const user = userEvent.setup();
    const onProjectChanged = vi.fn();
    vi.mocked(projects.update).mockResolvedValue({ ...project, outline_preset: "webnovel", episode_char_target: 5500 });

    renderContextPanel({
      project: { ...project, outline_preset: "webnovel", episode_char_target: 5000 },
      onProjectChanged,
    });
    openLengthSettings();

    const target = screen.getByLabelText("회차 목표");
    expect(target).toHaveValue("5000");

    await user.clear(target);
    await user.type(target, "5500");
    await user.tab();

    await waitFor(() => {
      expect(projects.update).toHaveBeenCalledWith({ id: "project-1", episode_char_target: 5500 });
    });
    expect(onProjectChanged).toHaveBeenCalledWith({ ...project, outline_preset: "webnovel", episode_char_target: 5500 });
  });

  it("shows today's writing progress when loaded", async () => {
    renderContextPanel({ todayChars: 1234 });

    expect(await screen.findByText("오늘 1,234자")).toBeInTheDocument();
  });

  it("shows web novel episode stock counts", async () => {
    renderContextPanel({
      project: { ...project, outline_preset: "webnovel" },
      episodeStock: { published: 1, stock: 2 },
    });

    expect(await screen.findByText("발행 1화 · 비축 2화")).toBeInTheDocument();
  });

  it("lets the project title be edited directly", async () => {
    const user = userEvent.setup();
    const onProjectTitleChange = vi.fn().mockResolvedValue(undefined);
    renderContextPanel({ onProjectTitleChange });

    const input = screen.getByLabelText("소설 제목");
    await user.clear(input);
    await user.type(input, "바뀐 제목");
    await user.tab();

    await waitFor(() => expect(onProjectTitleChange).toHaveBeenCalledWith("바뀐 제목"));
  });

  it("triggers scene mention scanning from the mentioned section", async () => {
    const user = userEvent.setup();
    const onAutoMention = vi.fn();
    renderContextPanel({ onAutoMention });

    await user.click(screen.getByRole("button", { name: /씬 스캔/ }));
    expect(onAutoMention).toHaveBeenCalledOnce();
  });

  it("renders visible writing sidebar labels in English when selected", async () => {
    mocks.settingsGet.mockResolvedValue({ language: "en" });

    renderContextPanel({ project: { ...project, outline: "", synopsis: "" }, charCount: 24, onAutoMention: vi.fn() });

    expect(await screen.findByText("This scene")).toBeInTheDocument();
    expect(screen.getByText("Typewriter mode")).toBeInTheDocument();
    expect(screen.getByLabelText("Project overview")).toBeInTheDocument();
    expect(screen.getByPlaceholderText("Logline, theme, main flow")).toBeInTheDocument();
    expect(screen.getByRole("button", { name: /Scan scene/ })).toBeInTheDocument();
  });

  // story-assist Phase 2, 2.D.2: the badge is this scene's own share of a
  // work-wide map, and it is a button only when the caller wired somewhere
  // for it to open.
  it("shows the open-observation badge for this scene and opens continuity on click", async () => {
    mocks.continuityOpenCounts.mockResolvedValue({ counts: { [node.id]: 2, other: 5 } });
    const onOpenContinuity = vi.fn();
    renderContextPanel({ onOpenContinuity });

    const badge = await screen.findByTestId("continuity-open-badge");
    expect(badge).toHaveTextContent("2");
    await userEvent.click(badge);
    expect(onOpenContinuity).toHaveBeenCalledTimes(1);
  });

  // continuity.set_status (a writer resolving an observation from Story
  // World) does not fire mcp-changed — only an agent's own tool calls do —
  // so the badge has to hear continuity-changed instead, or it would keep
  // showing a count the writer already acted on.
  it("refreshes the badge on a continuity-changed event rather than mcp-changed alone", async () => {
    mocks.continuityOpenCounts.mockResolvedValue({ counts: { [node.id]: 2 } });
    renderContextPanel({ onOpenContinuity: vi.fn() });

    const badge = await screen.findByTestId("continuity-open-badge");
    expect(badge).toHaveTextContent("2");

    mocks.continuityOpenCounts.mockResolvedValue({ counts: { [node.id]: 0 } });
    act(() => {
      events.listeners.get("continuity-changed")?.({ payload: { project_id: project.id, node_id: node.id } });
    });

    await waitFor(() => expect(screen.queryByTestId("continuity-open-badge")).not.toBeInTheDocument());
  });

  it("ignores a continuity-changed event for a different work", async () => {
    mocks.continuityOpenCounts.mockResolvedValue({ counts: { [node.id]: 2 } });
    renderContextPanel({ onOpenContinuity: vi.fn() });
    await screen.findByTestId("continuity-open-badge");
    const callsBefore = mocks.continuityOpenCounts.mock.calls.length;

    act(() => {
      events.listeners.get("continuity-changed")?.({ payload: { project_id: "other-project", node_id: node.id } });
    });

    // Give any stray refetch a turn to happen before asserting it did not.
    await Promise.resolve();
    expect(mocks.continuityOpenCounts.mock.calls.length).toBe(callsBefore);
  });

  it("shows no badge when this scene has no open observations", async () => {
    mocks.continuityOpenCounts.mockResolvedValue({ counts: { other: 5 } });
    renderContextPanel({ onOpenContinuity: vi.fn() });

    await screen.findByText("이 씬");
    expect(screen.queryByTestId("continuity-open-badge")).not.toBeInTheDocument();
  });

  it("shows no badge when the caller has not wired onOpenContinuity", async () => {
    mocks.continuityOpenCounts.mockResolvedValue({ counts: { [node.id]: 3 } });
    renderContextPanel();

    await waitFor(() => expect(mocks.continuityOpenCounts).toHaveBeenCalled());
    expect(screen.queryByTestId("continuity-open-badge")).not.toBeInTheDocument();
  });

  it("keeps the scene and the work on separate tabs and remembers the open one", async () => {
    const { unmount } = renderContextPanel();
    expect(screen.getByTestId("plot-panel")).toBeVisible();
    expect(screen.getByTestId("stats-section")).not.toBeVisible();

    const scene = screen.getByRole("tab", { name: "이 씬" });
    scene.focus();
    fireEvent.keyDown(scene, { key: "ArrowRight" });
    expect(screen.getByRole("tab", { name: "작품" })).toHaveFocus();
    expect(screen.getByTestId("stats-section")).toBeVisible();
    expect(screen.getByTestId("plot-panel")).not.toBeVisible();
    unmount();

    renderContextPanel();
    expect(screen.getByRole("tab", { name: "작품" })).toHaveAttribute("aria-selected", "true");
  });

  it("says what the length rule is while its settings are closed", () => {
    renderContextPanel({ project: { ...webnovel, episode_char_target: 6000 } });
    openWorkTab();
    expect(screen.getByText("회차 목표 6,000자 · 공백 포함")).toBeVisible();
  });
});
