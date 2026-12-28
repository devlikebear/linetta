import { render, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { MemoryRouter } from "react-router-dom";
import { beforeEach, describe, expect, it, vi } from "vitest";
import { I18nProvider } from "../lib/i18n";
import { Settings, rememberSettingsCategory } from "./Settings";

const mocks = vi.hoisted(() => ({
  settingsGet: vi.fn(),
  settingsSet: vi.fn(),
  gitSyncInit: vi.fn(),
  opsStatusGet: vi.fn(),
  opsStatusClearError: vi.fn(),
  providersListModels: vi.fn(),
  providersTest: vi.fn(),
  diagnosticsGet: vi.fn(),
  exportCompanionHistory: vi.fn(),
  openExternalUrl: vi.fn(),
}));

vi.mock("../lib/rpc", () => ({
  // A build that cannot run the model shows no meaning-search section; the
  // section has its own tests.
  semanticSearch: {
    status: () => Promise.resolve({ supported: false, enabled: false, model: { installed: false, downloading: false, received: 0, total: 0 } }),
    enable: vi.fn(),
    disable: vi.fn(),
  },
  // Rejecting hides the background-residence section, matching a shell
  // without those commands; BackgroundSection has its own tests.
  backgroundPrefsGet: () => Promise.reject(new Error("not in this test")),
  backgroundPrefsSet: () => Promise.reject(new Error("not in this test")),
  settings: {
    get: mocks.settingsGet,
    set: mocks.settingsSet,
  },
  gitSync: {
    init: mocks.gitSyncInit,
  },
  opsStatus: {
    get: mocks.opsStatusGet,
    clearError: mocks.opsStatusClearError,
  },
  // Mirrors ../lib/rpc exactly. `openRouter`, `webSearch` and
  // `providers.detectCli` used to be mocked here and no longer exist on the
  // real module — a mock for a method nothing can call tests nothing, and the
  // 1.0 leftovers had already drifted (an OpenRouter success message returning
  // provider "openai-codex" after a mechanical id rename).
  providers: {
    listModels: mocks.providersListModels,
    test: mocks.providersTest,
  },
  diagnostics: {
    get: mocks.diagnosticsGet,
  },
  exportApi: {
    companionHistory: mocks.exportCompanionHistory,
  },
  openExternalUrl: mocks.openExternalUrl,
}));

// ProviderSection and McpSection are stubbed to identifiable markers rather
// than mounted for real. This file's job is to prove Settings.tsx wires the
// right component to the right category/flag pair — ProviderSection already
// has 62 tests of its own (ProviderSection.test.tsx) that mount it directly,
// and duplicating its rpc/codex mock surface here would only make this file
// fragile to changes that have nothing to do with the wiring. A stub that
// renders its own name makes a category/component swap fail immediately.
vi.mock("../components/settings/SyncOverview", () => ({
  SyncOverview: () => <div data-testid="sync-overview-stub">sync-overview</div>,
}));
vi.mock("../components/settings/VaultSection", () => ({
  VaultSection: () => <div data-testid="vault-section-stub">vault-section</div>,
}));
vi.mock("../components/settings/ProviderSection", () => ({
  ProviderSection: () => <div data-testid="provider-section-stub">provider-section</div>,
}));
vi.mock("../components/settings/PublishSection", () => ({
  PublishSection: () => <div data-testid="publish-section-stub">publish-section</div>,
}));
vi.mock("../components/settings/ImageGenSection", () => ({
  ImageGenSection: () => <div id="image-settings" data-testid="image-section-stub">image-section</div>,
}));
vi.mock("../components/settings/WriterStyleSection", () => ({
  WriterStyleSection: () => <div data-testid="writer-style-section-stub">writer-style-section</div>,
}));
vi.mock("../components/settings/AgentUsageSection", () => ({
  AgentUsageSection: () => <div data-testid="agent-usage-section-stub">agent-usage-section</div>,
}));
vi.mock("../components/settings/QuotaSection", () => ({
  QuotaSection: () => <div data-testid="quota-section-stub">quota-section</div>,
}));
vi.mock("../components/settings/SummarizerSection", () => ({
  SummarizerSection: () => <div data-testid="summarizer-section-stub">summarizer-section</div>,
}));
vi.mock("../components/settings/UpdateSection", () => ({
  UpdateSection: () => null,
}));
vi.mock("../components/settings/McpSection", () => ({
  McpSection: () => <div data-testid="mcp-section-stub">mcp-section</div>,
}));
vi.mock("../components/settings/MemorySection", () => ({
  MemorySection: () => <div data-testid="memory-section-stub">memory-section</div>,
}));
vi.mock("../components/settings/SkillsSection", () => ({
  SkillsSection: () => <div data-testid="skills-section-stub">skills-section</div>,
}));

/** A diagnostics snapshot with the fields no test cares about already filled.
 *
 *  Only the capability flags decide what this screen renders, so those are
 *  what a test should have to state. Spelling out the other seven fields at
 *  each of nine call sites buried the one line that mattered. */
function diagnostics(caps: Record<string, unknown> = {}) {
  return {
    version: "",
    home: "",
    db_path: "",
    migration_version: 0,
    migration_count: 0,
    ops_status: [],
    unavailable_providers: [],
    git_sync_available: true,
    ...caps,
  };
}

function renderSettings() {
  return render(
    <MemoryRouter>
      <I18nProvider>
        <Settings />
      </I18nProvider>
    </MemoryRouter>,
  );
}

const baseSettings = {
  language: "ko" as const,
  provider: "openai-codex" as const,
  typewriter_default: true,
  focus_default: false,
  theme: "system" as const,
  palette: "hanji" as const,
  editor_font_size: 20,
  editor_line_height: 1.92,
  copy_profile: "plain" as const,
  git_sync_dir: "/tmp/linetta-sync",
  git_sync_commit_template: "Linetta sync {date}",
  backup_dir: "/tmp/linetta/backups",
  safety_checklist_dismissed: false,
  onboarding_tour_enabled: true,
  onboarding_tour_seen_version: "",
  web_search_provider: "brave" as const,
  web_search_api_key: "",
  web_search_api_key_set: true,
  ai_data_sharing_consent_version: 0,
  ai_data_sharing_consented_at: 0,
};


describe("Settings", () => {
  beforeEach(() => {
    vi.clearAllMocks();
    window.localStorage.removeItem("linetta:onboarding:manual-phase");
    window.localStorage.removeItem("linetta:onboarding:workspace-pending");
    // The sidebar remembers the last category per tab; tests must each start
    // from the default ("general") or they inherit the previous test's spot.
    window.sessionStorage.removeItem("linetta.settings.category");
    // Stateful settings mock mirroring the engine: patches merge onto the live
    // config, and the `providers` map merges per-key.
    let state: Record<string, unknown> = { ...baseSettings };
    mocks.settingsGet.mockImplementation(() => Promise.resolve({ ...state }));
    mocks.opsStatusGet.mockResolvedValue([]);
    mocks.settingsSet.mockImplementation((patch: Record<string, unknown>) => {
      // settings.go merges a provider patch onto the *existing* entry field by
      // field — a patch carrying only `model` must not wipe a stored
      // `consented_at`. Replacing the entry wholesale (what this mock used to
      // do) hides exactly the bug the engine's merge loop exists to avoid.
      const providerPatch = patch.providers as
        | Record<string, Record<string, unknown>>
        | undefined;
      const existing = (state.providers ?? {}) as Record<string, Record<string, unknown>>;
      const providers = { ...existing };
      for (const [id, entry] of Object.entries(providerPatch ?? {})) {
        const next = { ...(existing[id] ?? {}), ...entry };
        // The engine trims every string field it stores, deletes a stored key
        // when a patch carries an empty api_key, and redacts (never echoes) a
        // non-empty one.
        if (typeof next.model === "string") next.model = next.model.trim();
        if (typeof next.base_url === "string") next.base_url = next.base_url.trim();
        if (typeof next.api_key === "string") {
          next.api_key_set = next.api_key.trim() !== "";
          delete next.api_key;
        }
        providers[id] = next;
      }
      const nextPatch = { ...patch };
      if (typeof nextPatch.web_search_api_key === "string") {
        nextPatch.web_search_api_key_set = nextPatch.web_search_api_key !== "";
        nextPatch.web_search_api_key = "";
      }
      state = { ...state, ...nextPatch, providers };
      return Promise.resolve({ ...state });
    });
    mocks.diagnosticsGet.mockResolvedValue(diagnostics({ companion_history_exists: true }));
    mocks.exportCompanionHistory.mockResolvedValue({
      markdown: "# 리네타 컴패니언 기록",
      suggested_filename: "linetta-companion-20260825.md",
    });
    mocks.providersListModels.mockResolvedValue({ models: [] });
    // The engine answers providers.test with `{ok: true}` and nothing else —
    // a failure is an RPC error carrying a reason code, not a payload field.
    // #94 builds the provider pane against this shape.
    mocks.providersTest.mockResolvedValue({ ok: true });
  });

  it("renders backup, git sync, and degraded summarizer status", async () => {
    mocks.opsStatusGet.mockResolvedValue([
      {
        job_name: "backup.daily",
        last_started_at: 1780200000000,
        last_finished_at: 1780200001000,
        last_ok: true,
        last_error: "",
        metadata_json: "{\"backup_ran\":true,\"path\":\"/tmp/linetta/backups/library.db\"}",
      },
      {
        job_name: "git_sync",
        last_started_at: 1780200002000,
        last_finished_at: 1780200003000,
        last_ok: false,
        last_error: "git push: fatal: no upstream",
        metadata_json: "{\"files_written\":1,\"committed\":true,\"pushed\":false}",
      },
      {
        job_name: "summarizer",
        last_started_at: 1780200004000,
        last_finished_at: 1780200005000,
        last_ok: false,
        last_error: "provider unavailable",
        metadata_json: "{\"failure_count\":2}",
      },
    ]);

    const user = userEvent.setup();
    renderSettings();

    await user.click(await screen.findByTestId("settings-tab-backup"));
    expect(await screen.findByText("최근 백업 상태")).toBeInTheDocument();
    expect(screen.getByText(/백업 성공/)).toBeInTheDocument();
    // The degraded summarizer banner is global: visible from any category.
    expect(screen.getByText("요약기 상태")).toBeInTheDocument();
    expect(screen.getByText(/provider unavailable/)).toBeInTheDocument();

    await user.click(screen.getByTestId("settings-tab-sync"));
    expect(await screen.findByText(/git push: fatal: no upstream/)).toBeInTheDocument();
  });

  it("defaults to Korean and switches the settings UI to English", async () => {
    const user = userEvent.setup();
    renderSettings();

    const selector = await screen.findByLabelText("앱 언어");
    expect(selector).toHaveValue("ko");

    await user.selectOptions(selector, "en");

    await waitFor(() =>
      expect(mocks.settingsSet).toHaveBeenCalledWith({ language: "en" }),
    );
    expect(await screen.findByLabelText("App language")).toHaveValue("en");
    expect(screen.getByRole("heading", { name: "Settings" })).toBeInTheDocument();
  });

  it("persists onboarding tour toggle and queues a manual replay", async () => {
    const user = userEvent.setup();
    renderSettings();

    await user.click(await screen.findByRole("button", { name: /첫 실행 투어 자동 표시/ }));
    await waitFor(() =>
      expect(mocks.settingsSet).toHaveBeenCalledWith({ onboarding_tour_enabled: false }),
    );

    await user.click(screen.getByRole("button", { name: "투어 다시 보기" }));

    expect(window.localStorage.getItem("linetta:onboarding:manual-phase")).toBe("library");
  });

  it("persists editor theme and typography controls", async () => {
    const user = userEvent.setup();
    renderSettings();

    await user.click(await screen.findByTestId("settings-tab-writing"));
    expect(await screen.findByRole("heading", { name: "에디터" })).toBeInTheDocument();

    await user.click(screen.getByRole("button", { name: "다크" }));
    await waitFor(() =>
      expect(mocks.settingsSet).toHaveBeenCalledWith({ theme: "dark" }),
    );

    const fontSize = screen.getByLabelText("글자 크기");
    await user.clear(fontSize);
    await user.type(fontSize, "18");
    await waitFor(() =>
      expect(mocks.settingsSet).toHaveBeenCalledWith({ editor_font_size: 18 }),
    );

    const lineHeight = screen.getByLabelText("줄간격");
    await user.clear(lineHeight);
    await user.type(lineHeight, "2.1");
    await waitFor(() =>
      expect(mocks.settingsSet).toHaveBeenCalledWith({ editor_line_height: 2.1 }),
    );

    await user.selectOptions(screen.getByLabelText("복사 프로필"), "munpia");
    await waitFor(() =>
      expect(mocks.settingsSet).toHaveBeenCalledWith({ copy_profile: "munpia" }),
    );
  });

  it("persists the colour palette separately from the light/dark theme", async () => {
    const user = userEvent.setup();
    renderSettings();

    await user.click(await screen.findByTestId("settings-tab-writing"));
    const group = await screen.findByRole("radiogroup", { name: "종이" });
    const hanji = within(group).getByRole("radio", { name: /흰 종이/ });
    const press = within(group).getByRole("radio", { name: /회색/ });
    expect(hanji).toHaveAttribute("aria-checked", "true");

    await user.click(press);
    await waitFor(() =>
      expect(mocks.settingsSet).toHaveBeenCalledWith({ palette: "press" }),
    );
    await waitFor(() => expect(press).toHaveAttribute("aria-checked", "true"));
    expect(mocks.settingsSet).not.toHaveBeenCalledWith(
      expect.objectContaining({ theme: expect.anything() }),
    );
  });

  it("renders setup links and ops metadata in English when selected", async () => {
    mocks.settingsGet.mockResolvedValue({
      ...baseSettings,
      language: "en",
      web_search_api_key_set: false,
    });
    mocks.opsStatusGet.mockResolvedValue([
      {
        job_name: "git_sync",
        last_started_at: 1780200002000,
        last_finished_at: 1780200003000,
        last_ok: true,
        last_error: "",
        metadata_json: "{\"files_written\":1,\"committed\":true,\"pushed\":true}",
      },
      {
        job_name: "backup.daily",
        last_started_at: 1780200004000,
        last_finished_at: 1780200005000,
        last_ok: true,
        last_error: "",
        metadata_json: "{\"backup_ran\":true}",
      },
    ]);

    const user = userEvent.setup();
    renderSettings();

    await user.click(await screen.findByTestId("settings-tab-sync"));
    expect(await screen.findByText(/If the selected folder is not a git repository yet/)).toBeInTheDocument();
    expect(screen.getByText(/1 file/)).toBeInTheDocument();
    expect(screen.getByText(/Committed/)).toBeInTheDocument();
    expect(screen.getByText(/Pushed/)).toBeInTheDocument();

    await user.click(screen.getByTestId("settings-tab-backup"));
    expect(await screen.findByText(/New backup created/)).toBeInTheDocument();
  });

  it("shows Git Sync section as disabled (with note) when git_sync_available is false, and full section when true", async () => {
    // When git_sync_available is false, the section heading IS rendered but only with the unavailable note,
    // not with the full git-sync form (e.g. no folder input).
    mocks.diagnosticsGet.mockResolvedValue(diagnostics({ git_sync_available: false }));
    const user = userEvent.setup();
    const { unmount } = render(
      <MemoryRouter>
        <I18nProvider>
          <Settings />
        </I18nProvider>
      </MemoryRouter>,
    );

    await user.click(await screen.findByTestId("settings-tab-sync"));
    // Title is shown in the disabled state section
    expect(await screen.findByText("GitHub 동기화")).toBeInTheDocument();
    // The full form (folder input) must NOT appear
    expect(screen.queryByLabelText("git 폴더")).not.toBeInTheDocument();
    unmount();
    window.sessionStorage.removeItem("linetta.settings.category");

    // When git_sync_available is true, the full section (with folder input) IS rendered.
    mocks.diagnosticsGet.mockResolvedValue(diagnostics());
    renderSettings();

    await user.click(await screen.findByTestId("settings-tab-sync"));
    expect(await screen.findByText("GitHub 동기화")).toBeInTheDocument();
    expect(screen.getByLabelText("git 폴더")).toBeInTheDocument();
  });

  it("keeps the transcript export out of a library that never used the companion", async () => {
    mocks.diagnosticsGet.mockResolvedValue(diagnostics({ companion_history_exists: false }));
    const user = userEvent.setup();
    renderSettings();

    await user.click(await screen.findByTestId("settings-tab-backup"));
    await screen.findByText("최근 백업 상태");
    expect(screen.queryByTestId("legacy-ai-export")).toBeNull();
  });

  it("hands the companion record back before the companion goes away", async () => {
    const user = userEvent.setup();
    renderSettings();

    await user.click(await screen.findByTestId("settings-tab-backup"));
    await user.click(await screen.findByTestId("legacy-ai-export"));
    await waitFor(() => expect(mocks.exportCompanionHistory).toHaveBeenCalledTimes(1));
  });

  it("shows the provider item in the connect group when the agent is available", async () => {
    mocks.diagnosticsGet.mockResolvedValue(diagnostics({ companion_history_exists: true, agent_available: true }));
    renderSettings();

    expect(await screen.findByTestId("settings-tab-ai")).toBeInTheDocument();
  });

  it("hides it on a build without the agent", async () => {
    // agent_available omitted entirely — a mobile build's diagnostics
    // response, which does not link internal/agent at all.
    renderSettings();

    // Wait for the settings shell to finish loading before asserting an
    // absence, or the assertion would trivially pass before diagnostics ever
    // resolved.
    await screen.findByTestId("settings-tab-general");
    expect(screen.queryByTestId("settings-tab-ai")).not.toBeInTheDocument();
  });

  it("renders ProviderSection (not McpSection) under the providers nav item", async () => {
    mocks.diagnosticsGet.mockResolvedValue(diagnostics({ agent_available: true, mcp_available: true }));
    const user = userEvent.setup();
    renderSettings();

    await user.click(await screen.findByTestId("settings-tab-ai"));

    expect(await screen.findByTestId("provider-section-stub")).toBeInTheDocument();
    expect(screen.queryByTestId("mcp-section-stub")).not.toBeInTheDocument();
  });

  it("renders McpSection (not ProviderSection) under the mcp nav item", async () => {
    mocks.diagnosticsGet.mockResolvedValue(diagnostics({ agent_available: true, mcp_available: true }));
    const user = userEvent.setup();
    renderSettings();

    await user.click(await screen.findByTestId("settings-tab-mcp"));

    expect(await screen.findByTestId("mcp-section-stub")).toBeInTheDocument();
    expect(screen.queryByTestId("provider-section-stub")).not.toBeInTheDocument();
  });

  it("renders MemorySection under the memory nav item", async () => {
    mocks.diagnosticsGet.mockResolvedValue(diagnostics({ agent_available: true, mcp_available: false }));
    const user = userEvent.setup();
    renderSettings();

    // The built-in agent alone is enough: a memory is worth editing as soon as
    // anything reads it, and MCP is not what makes that true.
    await user.click(await screen.findByTestId("settings-tab-agent"));

    expect(await screen.findByTestId("memory-section-stub")).toBeInTheDocument();
  });

  it("hides memory entirely when nothing can read it", async () => {
    // No agent and no MCP: there is no reader, so the pane is not a setting —
    // it is a box whose contents nothing would ever load. The stale-category
    // path has to refuse it too, not just the nav.
    window.sessionStorage.setItem("linetta.settings.category", "memory");
    mocks.diagnosticsGet.mockResolvedValue(diagnostics({ agent_available: false, mcp_available: false }));
    renderSettings();

    await screen.findByTestId("settings-tab-general");
    expect(screen.queryByTestId("settings-tab-agent")).not.toBeInTheDocument();
    expect(screen.queryByTestId("memory-section-stub")).not.toBeInTheDocument();
  });

  it("shows Linetta Works first inside sync, with no vault pane of its own", async () => {
    mocks.diagnosticsGet.mockResolvedValue(diagnostics({ vault_available: true }));
    const user = userEvent.setup();
    renderSettings();

    await user.click(await screen.findByTestId("settings-tab-sync"));

    expect(screen.queryByTestId("settings-tab-vault")).not.toBeInTheDocument();
    const works = await screen.findByTestId("vault-section-stub");
    const git = screen.getByRole("heading", { name: "GitHub 동기화" });
    const folder = screen.getByRole("heading", { name: "폴더 동기화" });
    expect(works.compareDocumentPosition(git) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy();
    expect(git.compareDocumentPosition(folder) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy();
    expect(screen.getAllByText(/읽기 위한 Markdown을 내보냅니다/)).toHaveLength(2);
  });

  it("keeps GitHub and folder when this build has no Linetta Works", async () => {
    mocks.diagnosticsGet.mockResolvedValue(diagnostics({ vault_available: false }));
    const user = userEvent.setup();
    renderSettings();

    await user.click(await screen.findByTestId("settings-tab-sync"));

    expect(await screen.findByRole("heading", { name: "폴더 동기화" })).toBeInTheDocument();
    expect(screen.queryByTestId("vault-section-stub")).not.toBeInTheDocument();
  });

  it("opens sync when the stored category is the old vault pane", async () => {
    window.sessionStorage.setItem("linetta.settings.category", "vault");
    mocks.diagnosticsGet.mockResolvedValue(diagnostics({ vault_available: true }));
    renderSettings();

    expect(await screen.findByTestId("vault-section-stub")).toBeInTheDocument();
  });

  it("renders SkillsSection under the skills nav item", async () => {
    mocks.diagnosticsGet.mockResolvedValue(diagnostics({ agent_available: true, mcp_available: false }));
    const user = userEvent.setup();
    renderSettings();

    // Same gate as memory, and for the same reason: a skill is worth editing
    // as soon as anything can load it into a prompt.
    await user.click(await screen.findByTestId("settings-tab-agent"));

    expect(await screen.findByTestId("skills-section-stub")).toBeInTheDocument();
  });

  // The self-improvement loop's switch (#98 Task 10). It is ON unless the
  // writer says otherwise, so the first click must send false — and a payload
  // from an engine that predates the key must still read as on, or a writer
  // upgrading would find the feature silently switched off.
  it("turns the agent's self-review off from the skills pane", async () => {
    mocks.diagnosticsGet.mockResolvedValue(diagnostics({ agent_available: true, mcp_available: false }));
    const user = userEvent.setup();
    renderSettings();

    await user.click(await screen.findByTestId("settings-tab-agent"));
    const toggle = await screen.findByRole("button", { name: /작업이 끝나면 배운 것을 정리/ });
    expect(toggle.querySelector(".switch")).toHaveClass("on");

    await user.click(toggle);
    await waitFor(() =>
      expect(mocks.settingsSet).toHaveBeenCalledWith({ agent_self_review_enabled: false }),
    );
  });

  it("shows the self-review switch off when the writer has switched it off", async () => {
    mocks.diagnosticsGet.mockResolvedValue(diagnostics({ agent_available: true, mcp_available: false }));
    mocks.settingsGet.mockResolvedValue({ ...baseSettings, agent_self_review_enabled: false });
    const user = userEvent.setup();
    renderSettings();

    await user.click(await screen.findByTestId("settings-tab-agent"));
    const toggle = await screen.findByRole("button", { name: /작업이 끝나면 배운 것을 정리/ });
    expect(toggle.querySelector(".switch")).not.toHaveClass("on");

    await user.click(toggle);
    await waitFor(() =>
      expect(mocks.settingsSet).toHaveBeenCalledWith({ agent_self_review_enabled: true }),
    );
  });

  it("hides skills entirely when nothing can read them", async () => {
    // No agent and no MCP: nothing would ever load a skill, so the pane is a
    // folder editor for a folder with no reader. The stale-category path has
    // to refuse it too, not just the nav.
    window.sessionStorage.setItem("linetta.settings.category", "skills");
    mocks.diagnosticsGet.mockResolvedValue(diagnostics({ agent_available: false, mcp_available: false }));
    renderSettings();

    await screen.findByTestId("settings-tab-general");
    expect(screen.queryByTestId("settings-tab-agent")).not.toBeInTheDocument();
    expect(screen.queryByTestId("skills-section-stub")).not.toBeInTheDocument();
  });

  it("does not render ProviderSection when only mcp_available is true (gate is agent_available)", async () => {
    // A category value survives in sessionStorage across a diagnostics
    // change (a previous run had the agent, this one does not). The nav
    // item itself would already be hidden in this state, but the render
    // branch must independently refuse to mount ProviderSection off a
    // stale "providers" category — it must check agent_available, not
    // mcp_available, even though both flags are booleans on the same
    // response and a copy-paste could swap which one gates the branch.
    window.sessionStorage.setItem("linetta.settings.category", "providers");
    mocks.diagnosticsGet.mockResolvedValue(diagnostics({ agent_available: false, mcp_available: true }));
    renderSettings();

    await screen.findByTestId("settings-tab-general");
    expect(screen.queryByTestId("provider-section-stub")).not.toBeInTheDocument();
  });

  it("lists the provider nav item above the mcp one when both are available", async () => {
    mocks.diagnosticsGet.mockResolvedValue(diagnostics({ agent_available: true, mcp_available: true }));
    renderSettings();

    const providersItem = await screen.findByTestId("settings-tab-ai");
    const mcpItem = await screen.findByTestId("settings-tab-mcp");

    expect(
      providersItem.compareDocumentPosition(mcpItem) & Node.DOCUMENT_POSITION_FOLLOWING,
    ).toBeTruthy();
  });

  /* -------------------------------------------------------------------------
   * Tabs: several panes on one page, grouped by kind.
   * ---------------------------------------------------------------------- */

  it("puts the provider and image panes on one tab", async () => {
    mocks.diagnosticsGet.mockResolvedValue(diagnostics({ agent_available: true }));
    const user = userEvent.setup();
    renderSettings();

    await user.click(await screen.findByTestId("settings-tab-ai"));

    expect(await screen.findByTestId("provider-section-stub")).toBeInTheDocument();
    expect(screen.getByTestId("image-section-stub")).toBeInTheDocument();
  });

  it("puts the tool budget, memory and skills on one tab", async () => {
    mocks.diagnosticsGet.mockResolvedValue(diagnostics({ agent_available: true }));
    const user = userEvent.setup();
    renderSettings();

    await user.click(await screen.findByTestId("settings-tab-agent"));

    expect(await screen.findByLabelText("한 턴 도구 호출 한도")).toBeInTheDocument();
    expect(screen.getByTestId("memory-section-stub")).toBeInTheDocument();
    expect(screen.getByTestId("skills-section-stub")).toBeInTheDocument();
  });

  it("marks only the open tab as current", async () => {
    const user = userEvent.setup();
    renderSettings();

    const general = await screen.findByTestId("settings-tab-general");
    expect(general).toHaveAttribute("aria-current", "page");

    await user.click(screen.getByTestId("settings-tab-backup"));

    expect(general).not.toHaveAttribute("aria-current");
    expect(screen.getByTestId("settings-tab-backup")).toHaveAttribute("aria-current", "page");
  });

  it.each([
    ["providers", "ai"],
    ["images", "ai"],
    ["editor", "writing"],
    ["memory", "agent"],
    ["vault", "sync"],
    ["background", "general"],
    ["publish", "publish"],
  ])("opens a stored %s on the %s tab", async (stored, tab) => {
    window.sessionStorage.setItem("linetta.settings.category", stored);
    mocks.diagnosticsGet.mockResolvedValue(
      diagnostics({ agent_available: true, publish_available: true, vault_available: true }),
    );
    renderSettings();

    expect(await screen.findByTestId(`settings-tab-${tab}`)).toHaveAttribute("aria-current", "page");
  });

  it("scrolls to image generation when sent there", async () => {
    rememberSettingsCategory("images");
    mocks.diagnosticsGet.mockResolvedValue(diagnostics({ agent_available: true }));
    const scrollIntoView = vi.fn();
    Element.prototype.scrollIntoView = scrollIntoView;
    renderSettings();

    await screen.findByTestId("image-section-stub");

    expect(scrollIntoView).toHaveBeenCalledWith({ block: "start" });
    expect(scrollIntoView.mock.contexts).toContain(document.getElementById("image-settings"));
  });

  /* -------------------------------------------------------------------------
   * #99: the tool budget pane.
   * ---------------------------------------------------------------------- */

  // A bare switch is not a budget. The pane has to say how many tools the
  // agent gets right now and what each group costs, or the writer has no
  // basis for the trade — and the count has to move when a switch does, or it
  // is decoration.
  it("shows the tool count and tracks it as the switches change", async () => {
    mocks.diagnosticsGet.mockResolvedValue(diagnostics({ agent_available: true, mcp_available: false }));
    mocks.settingsGet.mockResolvedValue({
      ...baseSettings,
      tool_budget: {
        tools: 19,
        bytes: 27687,
        memory: { tools: 1, bytes: 1357 },
        skills: { tools: 2, bytes: 4636 },
      },
    });
    const user = userEvent.setup();
    renderSettings();

    await user.click(await screen.findByTestId("settings-tab-agent"));
    expect(await screen.findByTestId("tool-budget-current")).toHaveTextContent("19");
    expect(screen.getByTestId("tool-budget-current")).toHaveTextContent("27.0 kB");
    // Each group's own price, so the writer knows what they would be buying
    // back by switching it on again.
    expect(screen.getByTestId("tool-budget-memory")).toHaveTextContent("1.3 kB");
    expect(screen.getByTestId("tool-budget-skills")).toHaveTextContent("4.5 kB");

    // The engine re-measures on the way back out of settings.set — the pane
    // renders whatever that call returns — so the number moves on the same
    // click that throws the switch. This mock stands in for that measurement.
    mocks.settingsSet.mockResolvedValue({
      ...baseSettings,
      skill_tools_enabled: false,
      tool_budget: {
        tools: 17,
        bytes: 23051,
        memory: { tools: 1, bytes: 1357 },
        skills: { tools: 2, bytes: 4636 },
      },
    });
    await user.click(screen.getByRole("button", { name: /스킬 툴/ }));
    await waitFor(() =>
      expect(mocks.settingsSet).toHaveBeenCalledWith({ skill_tools_enabled: false }),
    );
    await waitFor(() => expect(screen.getByTestId("tool-budget-current")).toHaveTextContent("17"));
  });

  // story-assist Phase 2's Review group follows the same contract as Memory
  // and Skills above: on by default, its own measured cost shown whether or
  // not it is currently on, and a click flips exactly that one switch.
  it("shows the Review group's cost and flips only that switch", async () => {
    mocks.diagnosticsGet.mockResolvedValue(diagnostics({ agent_available: true, mcp_available: false }));
    mocks.settingsGet.mockResolvedValue({
      ...baseSettings,
      tool_budget: {
        tools: 20,
        bytes: 29000,
        memory: { tools: 1, bytes: 1357 },
        skills: { tools: 2, bytes: 4636 },
        review: { tools: 1, bytes: 1313 },
      },
    });
    const user = userEvent.setup();
    renderSettings();

    await user.click(await screen.findByTestId("settings-tab-agent"));
    expect(screen.getByTestId("tool-budget-review")).toHaveTextContent("1.3 kB");

    mocks.settingsSet.mockResolvedValue({ ...baseSettings, review_tools_enabled: false });
    await user.click(screen.getByRole("button", { name: /점검·제안/ }));
    await waitFor(() =>
      expect(mocks.settingsSet).toHaveBeenCalledWith({ review_tools_enabled: false }),
    );
  });

  it("says why settlement does not run while Check & propose is off", async () => {
    mocks.diagnosticsGet.mockResolvedValue(diagnostics({ agent_available: true, mcp_available: false }));
    mocks.settingsGet.mockResolvedValue({ ...baseSettings, review_tools_enabled: false, agent_settlement_enabled: true });
    const user = userEvent.setup();
    renderSettings();
    await user.click(await screen.findByTestId("settings-tab-agent"));
    expect(await screen.findByRole("button", { name: /쓴 화의 사실을 원장에 정리.*지금은 작동하지 않습니다/ })).toBeInTheDocument();
    // Off by the writer's own hand, a pass needs no reason.
    expect(screen.getByRole("button", { name: /쓴 화를 독립적으로 검수/ })).not.toHaveTextContent("지금은 작동하지 않습니다");
  });

  it("saves the per-turn tool-call limit on blur and pulls an out-of-range value to the bound", async () => {
    mocks.diagnosticsGet.mockResolvedValue(diagnostics({ agent_available: true, mcp_available: false }));
    mocks.settingsGet.mockResolvedValue({ ...baseSettings });
    mocks.settingsSet.mockImplementation((patch: Record<string, unknown>) =>
      Promise.resolve({ ...baseSettings, ...patch }),
    );
    const user = userEvent.setup();
    renderSettings();

    await user.click(await screen.findByTestId("settings-tab-agent"));
    const input = (await screen.findByTestId("agent-max-tool-calls")) as HTMLInputElement;
    // A payload from an engine that predates the key shows the default.
    expect(input.value).toBe("48");

    await user.clear(input);
    await user.type(input, "120");
    // Not per keystroke: "12" is in range too, and is not what was meant.
    expect(mocks.settingsSet).not.toHaveBeenCalled();
    await user.tab();
    await waitFor(() =>
      expect(mocks.settingsSet).toHaveBeenCalledWith({ agent_max_tool_calls: 120 }),
    );

    const again = (await screen.findByTestId("agent-max-tool-calls")) as HTMLInputElement;
    await waitFor(() => expect(again).not.toBeDisabled());
    await user.clear(again);
    await user.type(again, "5000{Enter}");
    await waitFor(() =>
      expect(mocks.settingsSet).toHaveBeenLastCalledWith({ agent_max_tool_calls: 200 }),
    );
  });

  it("saves the thinking depth and offers the model default first", async () => {
    mocks.diagnosticsGet.mockResolvedValue(diagnostics({ agent_available: true, mcp_available: false }));
    mocks.settingsGet.mockResolvedValue({ ...baseSettings });
    mocks.settingsSet.mockImplementation((patch: Record<string, unknown>) =>
      Promise.resolve({ ...baseSettings, ...patch }),
    );
    const user = userEvent.setup();
    renderSettings();

    await user.click(await screen.findByTestId("settings-tab-agent"));
    const select = (await screen.findByTestId("agent-reasoning-effort")) as HTMLSelectElement;
    // An engine that predates the key sends nothing, which must read as the
    // model's own default rather than as some level.
    expect(select.value).toBe("");

    await user.selectOptions(select, "medium");
    await waitFor(() =>
      expect(mocks.settingsSet).toHaveBeenLastCalledWith({ agent_reasoning_effort: "medium" }),
    );
    await waitFor(() => expect(screen.getByTestId("agent-reasoning-effort")).not.toBeDisabled());
    await user.selectOptions(screen.getByTestId("agent-reasoning-effort"), "");
    await waitFor(() =>
      expect(mocks.settingsSet).toHaveBeenLastCalledWith({ agent_reasoning_effort: "" }),
    );
  });

  it("switches organizing on and picks when it runs (#387)", async () => {
    mocks.diagnosticsGet.mockResolvedValue(diagnostics({ agent_available: true, mcp_available: false }));
    mocks.settingsGet.mockResolvedValue({ ...baseSettings });
    mocks.settingsSet.mockImplementation((patch: Record<string, unknown>) =>
      Promise.resolve({ ...baseSettings, ...patch }),
    );
    const user = userEvent.setup();
    renderSettings();

    await user.click(await screen.findByTestId("settings-tab-agent"));
    // Off by default, and the moment is chosen only once it is on.
    expect(screen.queryByTestId("organize-trigger")).toBeNull();
    await user.click(await screen.findByTestId("organize-enabled"));
    await waitFor(() => expect(mocks.settingsSet).toHaveBeenLastCalledWith({ agent_organize_enabled: true }));
    const select = (await screen.findByTestId("organize-trigger")) as HTMLSelectElement;
    expect(select.value).toBe("leave");
    await waitFor(() => expect(screen.getByTestId("organize-trigger")).not.toBeDisabled());
    await user.selectOptions(screen.getByTestId("organize-trigger"), "idle");
    await waitFor(() => expect(mocks.settingsSet).toHaveBeenLastCalledWith({ agent_organize_trigger: "idle" }));
  });

  it("treats a blank history budget as automatic and pulls a number into range", async () => {
    mocks.diagnosticsGet.mockResolvedValue(diagnostics({ agent_available: true, mcp_available: false }));
    mocks.settingsGet.mockResolvedValue({ ...baseSettings });
    mocks.settingsSet.mockImplementation((patch: Record<string, unknown>) =>
      Promise.resolve({ ...baseSettings, ...patch }),
    );
    const user = userEvent.setup();
    renderSettings();

    await user.click(await screen.findByTestId("settings-tab-agent"));
    const input = (await screen.findByTestId("agent-history-budget")) as HTMLInputElement;
    expect(input.value).toBe("");

    await user.type(input, "5000{Enter}");
    await waitFor(() =>
      expect(mocks.settingsSet).toHaveBeenLastCalledWith({ agent_history_budget: 20000 }),
    );

    const again = (await screen.findByTestId("agent-history-budget")) as HTMLInputElement;
    await waitFor(() => expect(again).not.toBeDisabled());
    await user.clear(again);
    await user.tab();
    await waitFor(() =>
      expect(mocks.settingsSet).toHaveBeenLastCalledWith({ agent_history_budget: 0 }),
    );
  });

  // Both switches are ON unless the writer says otherwise, so the first click
  // sends false — and a payload from an engine that predates the keys must
  // still read as on, or upgrading would silently take the tools away.
  it("turns each tool group off and back on independently", async () => {
    mocks.diagnosticsGet.mockResolvedValue(diagnostics({ agent_available: true, mcp_available: false }));
    const user = userEvent.setup();
    renderSettings();

    await user.click(await screen.findByTestId("settings-tab-agent"));
    const memory = await screen.findByRole("button", { name: /기억 툴/ });
    const skills = screen.getByRole("button", { name: /스킬 툴/ });
    expect(memory.querySelector(".switch")).toHaveClass("on");
    expect(skills.querySelector(".switch")).toHaveClass("on");

    await user.click(memory);
    await waitFor(() =>
      expect(mocks.settingsSet).toHaveBeenCalledWith({ memory_tools_enabled: false }),
    );
    // One switch must not carry the other: two groups, two decisions.
    expect(mocks.settingsSet).not.toHaveBeenCalledWith(
      expect.objectContaining({ skill_tools_enabled: expect.anything() }),
    );
  });

  it("shows a group off when the writer has switched it off", async () => {
    mocks.diagnosticsGet.mockResolvedValue(diagnostics({ agent_available: true, mcp_available: false }));
    mocks.settingsGet.mockResolvedValue({ ...baseSettings, memory_tools_enabled: false });
    const user = userEvent.setup();
    renderSettings();

    await user.click(await screen.findByTestId("settings-tab-agent"));
    const memory = await screen.findByRole("button", { name: /기억 툴/ });
    expect(memory.querySelector(".switch")).not.toHaveClass("on");

    await user.click(memory);
    await waitFor(() =>
      expect(mocks.settingsSet).toHaveBeenCalledWith({ memory_tools_enabled: true }),
    );
  });

  // An engine that cannot measure the budget (mobile, or one older than this
  // change) sends no tool_budget at all. The switches still work; the pane
  // simply says nothing about cost rather than inventing a number — which is
  // the drift this feature exists to avoid.
  it("draws the switches without numbers when the engine reports no budget", async () => {
    mocks.diagnosticsGet.mockResolvedValue(diagnostics({ agent_available: true, mcp_available: false }));
    const user = userEvent.setup();
    renderSettings();

    await user.click(await screen.findByTestId("settings-tab-agent"));
    expect(await screen.findByRole("button", { name: /기억 툴/ })).toBeInTheDocument();
    expect(screen.queryByTestId("tool-budget-current")).not.toBeInTheDocument();
    expect(screen.queryByTestId("tool-budget-memory")).not.toBeInTheDocument();
  });

  // A budget of zero is not the same as no budget, and only one of them is
  // true. When the engine's measurement fails it can answer with a
  // well-formed {tools: 0, bytes: 0, …} — nothing in that payload says
  // "unknown" — and a pane that gates on the object alone renders "the agent
  // currently gets 0 tools — about 0.0 kB" over a tool set of nineteen. Zero
  // is not a state this pane can honestly be in: the manuscript tools are
  // unconditional and no switch removes them.
  it("draws no numbers when the engine reports a budget of zero", async () => {
    mocks.diagnosticsGet.mockResolvedValue(diagnostics({ agent_available: true, mcp_available: false }));
    mocks.settingsGet.mockResolvedValue({
      ...baseSettings,
      tool_budget: {
        tools: 0,
        bytes: 0,
        memory: { tools: 0, bytes: 0 },
        skills: { tools: 0, bytes: 0 },
      },
    });
    const user = userEvent.setup();
    renderSettings();

    await user.click(await screen.findByTestId("settings-tab-agent"));
    // The switches are still there — an unmeasurable budget does not take the
    // writer's control away.
    expect(await screen.findByRole("button", { name: /기억 툴/ })).toBeInTheDocument();
    expect(screen.queryByTestId("tool-budget-current")).not.toBeInTheDocument();
    expect(screen.queryByTestId("tool-budget-memory")).not.toBeInTheDocument();
    expect(screen.queryByTestId("tool-budget-skills")).not.toBeInTheDocument();
  });

  // With the skills tools off, the Skills pane still lets the writer author
  // skills — which is right, they are the writer's documents — but nothing
  // reads them, and the self-review switch below governs a pass that can
  // never fire. The pane has to say so.
  it("says so in the Skills pane when the skills tools are switched off", async () => {
    mocks.diagnosticsGet.mockResolvedValue(diagnostics({ agent_available: true, mcp_available: false }));
    mocks.settingsGet.mockResolvedValue({ ...baseSettings, skill_tools_enabled: false });
    const user = userEvent.setup();
    renderSettings();

    await user.click(await screen.findByTestId("settings-tab-agent"));
    const notice = await screen.findByTestId("skills-tools-off");
    // It names where to switch them back on, or the writer is told about a
    // control they now have to hunt for.
    expect(notice).toHaveTextContent("툴 예산");
  });

  it("shows no such notice while the skills tools are on", async () => {
    mocks.diagnosticsGet.mockResolvedValue(diagnostics({ agent_available: true, mcp_available: false }));
    const user = userEvent.setup();
    renderSettings();

    await user.click(await screen.findByTestId("settings-tab-agent"));
    expect(await screen.findByText(/스스로 익히기/)).toBeInTheDocument();
    expect(screen.queryByTestId("skills-tools-off")).not.toBeInTheDocument();
  });
});
