import type { CharacterVisualSheet, ReferenceImageMeta, ArtStyle, StyleAnchorComparison, StyleApproveMode, StyleCheckResult, StyleCorrection, StyleCorrectionInput, StyleCorrectionStatus, StyleDraftState, StyleRules, StyleRulesState, WriterStyleRules, WriterStyleState } from "./types";
import type { ArchivedNote } from "./types";
import type { TrialStatus } from "./types";
import type { AgentReviewStatus, AgentUsageSummary } from "./types";
import type { WorksGalleryPage } from "./types";
import type { ManuscriptPages, SubmissionReport } from "./types";
import type { FocusState, SceneIntent, SceneIntentState } from "./types";
import type { ContinuityCheck, ContinuityObservation, ContinuityOpenCounts, ContinuityStatus } from "./types";
import type { KnowsAt, LedgerEntry, LedgerKind, LedgerState, LedgerStatus, LedgerTimeline, PartArc, PendingSettlement, StoryTime } from "./types";
import type {
  AcceptSuggestionsResult,
  ExtractionEstimate,
  ExtractionProgress,
  Forecast,
  ProposalOp,
  SelectForecastResult,
  DismissedName, SuggestionBatch,
  SuggestionItemStatus,
} from "./types";
import type { IllustrationComposition, IllustrationFormat, IllustrationGenerateInput, IllustrationMeta, IllustrationRepresentatives, IllustrationRequest, IllustrationRequestEdits, IllustrationRequestStatus, ImageProviderStatus } from "./types";
import type { SyncPreview, SyncStatus, SyncTargets, VaultItems, VaultOverview, VaultPullResult, VaultPushResult, VaultResolveResult, VaultSetupResult, VaultWorkStatus } from "./types";
import { invoke } from "@tauri-apps/api/core";
import type {
  AgentConversation, AgentHistoryRow,
  AgentImage,
  AgentPrompt,
  SummarizerUsage,
  AgentRunResult,
  AgentSelection,
  AgentSteerResult,
  AgentRunStatus,
  ApplyContextResult,
  ApplyContextSelection,
  Beat,
  CodexLoginStart,
  CodexStatus,
  PublishConnectStatus,
  PublishApprovalRequest,
  PublishCoverView,
  PublishEpisodeView,
  PublishResult,
  PublishSerialStatus,
  PublishSheetsStatus,
  PublishWorkStatus,
  PublishWorkView,
  ConsistencyInput,
  ConsistencyReport,
  ContextChangeInput,
  ContextChangePlan,
  ContextTarget,
  DiagnosticsSnapshot,
  EngineStatus,
  Entity,
  ExportPayload,
  ExportDocumentPayload, ExportDocumentRequest, ExportTextPayload,
  FactCard,
  FolderSyncResult,
  GitSyncInitResult,
  GitSyncResult,
  McpActivityEntry,
  McpClientStatus,
  McpConnectOutcome,
  McpStatus,
  McpTokenResult,
  MemoryDocument,
  MemoryState,
  Skill,
  OrphanedSkillsResult,
  SkillDeleteResult,
  SkillScope,
  SkillVersion,
  SkillWriteResult,
  SkillsListResult,
  ImportMarkdownResult,
  ImportPreviewResult,
  ListProjectsParams,
  ManuscriptSearchHit,
  NewBeatInput,
  NewEntityInput,
  NewFactFromUrlInput,
  NewFactInput,
  NewNoteInput,
  NewProjectInput,
  NewRelationshipInput,
  NewRelationshipPairInput,
  NewThreadInput,
  NodeRow,
  NodeStatus,
  Note,
  NotePosition,
  OpsStatus,
  PlotSpine,
  Project,
  ProviderQuota,
  ProviderStatus,
  Relationship,
  ResolveTargetInput,
  ReplacePlan,
  ApplyReplaceResult,
  RelinkPreview,
  RelinkResult,
  SceneMention,
  SearchResult,
  Settings,
  SettingsPatch,
  Snapshot,
  SnapshotCurrentComparison,
  SnapshotEntry,
  Thread,
  UpdateBeatInput,
  UpdateEntityInput,
  UpdateFactInput,
  UpdateNoteInput,
  UpdateProjectInput,
  UpdateRelationshipInput,
  SemanticStatus,
  OrganizeResult,
  WorldAction,
  WorldEditStart,
  ChangeRelationshipInput,
  RelationshipGraph,
  UpdateThreadInput,
  WritingStatsDay,
  WritingStatsSummary,
  WritingStatsToday,
} from "./types";

// Tauri commands defined in src-tauri.

export async function enginePing(): Promise<string> {
  return invoke<string>("engine_ping");
}

export async function engineStatus(): Promise<EngineStatus> {
  return invoke<EngineStatus>("engine_status");
}

export async function openRecoveryFolder(): Promise<void> {
  return invoke<void>("open_recovery_folder");
}

/** Tray residence + login autostart (#81). Desktop shells only — the invoke
 *  rejects on mobile, which the settings pane uses to hide the section. */
export interface BackgroundPrefs {
  close_to_tray: boolean;
  autostart: boolean;
}

export async function backgroundPrefsGet(): Promise<BackgroundPrefs> {
  return invoke<BackgroundPrefs>("background_prefs_get");
}

export async function backgroundPrefsSet(patch: {
  closeToTray?: boolean;
  autostart?: boolean;
  language?: string;
}): Promise<BackgroundPrefs> {
  return invoke<BackgroundPrefs>("background_prefs_set", patch);
}

/** The app updating itself. Direct-download desktop builds only: where a store
 *  does it the commands do not exist and `updateStatus` rejects. */
export interface UpdateStatus {
  phase:
    | "unsupported"
    | "idle"
    | "checking"
    | "up_to_date"
    | "available"
    | "downloading"
    | "ready"
    | "installing"
    | "failed";
  current: string;
  version: string | null;
  downloaded: number;
  total: number | null;
  error: string | null;
  /** The writer asked for this check. */
  explicit: boolean;
  dismissed: boolean;
  auto: boolean;
  applies_on_quit: boolean;
}

export async function updateStatus(): Promise<UpdateStatus> {
  return invoke<UpdateStatus>("update_status");
}

export async function updateCheck(): Promise<void> {
  return invoke<void>("update_check");
}

export async function updateDownload(): Promise<void> {
  return invoke<void>("update_download");
}

/** Installs the downloaded release and ends this process. Go through
 *  `useUpdateRestart`, which saves the open scene first. */
export async function updateRestart(): Promise<void> {
  return invoke<void>("update_restart");
}

export async function updateDismiss(): Promise<UpdateStatus> {
  return invoke<UpdateStatus>("update_dismiss");
}

export async function updateSetAuto(enabled: boolean): Promise<UpdateStatus> {
  return invoke<UpdateStatus>("update_set_auto", { enabled });
}

export async function updateOpenReleasePage(): Promise<void> {
  return invoke<void>("update_open_release_page");
}

export async function restoreLatestBackup(): Promise<{
  backup_path: string;
  quarantined_path: string | null;
}> {
  return invoke("restore_latest_backup");
}

/** Absolute path to the bundled MCP bridge, or null when this build ships
 *  without it (Mac App Store) or the dev build has not run the build script.
 *  The settings pane prints it into the writer's client config, so a guess
 *  would produce a snippet that silently fails. */
export async function mcpBridgePath(): Promise<string | null> {
  return invoke<string | null>("mcp_bridge_path");
}

/** Which supported MCP clients are on this machine, and whether their config
 *  already carries a linetta entry. */
export async function mcpClientStatus(): Promise<McpClientStatus[]> {
  return invoke<McpClientStatus[]>("mcp_client_status");
}

/** One-click connect: registers the stdio bridge with the given client. The
 *  shell backs up any config file it touches. */
export async function mcpConnectClient(client: string): Promise<McpConnectOutcome> {
  return invoke<McpConnectOutcome>("mcp_connect_client", { client });
}

export async function openPath(path: string): Promise<void> {
  return invoke<void>("open_path", { path });
}

/** Open an external URL in the OS browser. `window.open` cannot reach it. */
export async function openExternalUrl(url: string): Promise<void> {
  return invoke<void>("open_external_url", { url });
}

export async function setFolderSyncDir(path: string): Promise<void> {
  return invoke<void>("set_folder_sync_dir", { path });
}

export async function folderSyncNow(): Promise<FolderSyncResult> {
  return invoke<FolderSyncResult>("folder_sync_now");
}

/** The engine's rpc.CodeContentConflict: a save was rejected because the
 *  node's content changed since the caller last read it (optimistic-lock
 *  mismatch on nodes.update_content). Kept in sync with
 *  engine/internal/rpc/server.go. */
export const RPC_CODE_CONTENT_CONFLICT = -32009;

export class RpcError extends Error {
  readonly code?: number;
  readonly data?: unknown;
  readonly method: string;
  readonly requestId?: number;

  constructor(method: string, message: string, code?: number, data?: unknown, requestId?: number) {
    super(message);
    this.name = "RpcError";
    this.method = method;
    this.code = code;
    this.data = data;
    this.requestId = requestId;
  }
}

function normalizeRpcError(method: string, error: unknown): RpcError {
  if (error && typeof error === "object") {
    const wire = error as { code?: unknown; message?: unknown; data?: unknown; request_id?: unknown };
    if (typeof wire.message === "string") {
      return new RpcError(
        method,
        wire.message,
        typeof wire.code === "number" ? wire.code : undefined,
        wire.data,
        typeof wire.request_id === "number" ? wire.request_id : undefined,
      );
    }
  }
  return new RpcError(method, error instanceof Error ? error.message : String(error));
}

export async function rpcCall<T>(method: string, params?: unknown): Promise<T> {
  try {
    return await invoke<T>("engine_call", { method, params: params ?? null });
  } catch (error) {
    throw normalizeRpcError(method, error);
  }
}


export const projects = {
  /** A copy under a new id for trying a big change on. Publishing stays with the original. */
  duplicate: (id: string, titleSuffix: string) =>
    rpcCall<{ project_id: string }>("projects.duplicate", { project_id: id, title_suffix: titleSuffix }),
  create: (input: NewProjectInput) => rpcCall<Project>("projects.create", input),
  list: (params: ListProjectsParams = {}) => rpcCall<Project[]>("projects.list", params),
  get: (id: string) => rpcCall<Project>("projects.get", { id }),
  update: (input: UpdateProjectInput) => rpcCall<Project>("projects.update", input),
  clearSynopsis: (id: string) => rpcCall<Project>("projects.clear_synopsis", { id }),
  /** The writer's provider writes the synopsis (#135). Refused unless AI
   *  summaries are on and the provider is consented to. */
  rewriteSynopsis: (id: string) => rpcCall<Project>("projects.rewrite_synopsis", { id }),
  /** The work against its submission rule: episodes, their length, the whole work, the synopsis. */
  submissionCheck: (id: string) => rpcCall<SubmissionReport>("projects.submission_check", { id }),
  /** The work in 200-character manuscript sheets, a rough count (episode-length Phase 4). */
  manuscriptPages: (id: string) => rpcCall<ManuscriptPages>("projects.manuscript_pages", { id }),
  archive: (id: string) => rpcCall<{ ok: true }>("projects.archive", { id }),
  restore: (id: string) => rpcCall<{ ok: true }>("projects.restore", { id }),
  delete: (id: string) => rpcCall<{ ok: true }>("projects.delete", { id }),
};

export const nodes = {
  setPlan: (id: string, plan: string) => rpcCall<{ ok: boolean }>("nodes.set_plan", { id, plan }),
  get: (id: string) => rpcCall<NodeRow>("nodes.get", { id }),
  updateContent: (id: string, doc: string, expectedContentVersion?: number) =>
    rpcCall<NodeRow>("nodes.update_content", {
      id,
      doc,
      ...(expectedContentVersion === undefined
        ? {}
        : { expected_content_version: expectedContentVersion }),
    }),
  setLastOpened: (projectId: string, nodeId: string) =>
    rpcCall<{ ok: true }>("nodes.set_last_opened", { project_id: projectId, node_id: nodeId }),
  listTree: (projectId: string) =>
    rpcCall<NodeRow[]>("nodes.list_tree", { project_id: projectId }),
  createSibling: (referenceId: string, kind: "leaf" | "container", label: string, title: string) =>
    rpcCall<NodeRow>("nodes.create_sibling", { reference_id: referenceId, kind, label, title }),
  createChild: (parentId: string, kind: "leaf" | "container", label: string, title: string) =>
    rpcCall<NodeRow>("nodes.create_child", { parent_id: parentId, kind, label, title }),
  moveToParent: (id: string, parentId: string) =>
    rpcCall<{ ok: true }>("nodes.move_to_parent", { id, parent_id: parentId }),
  moveTo: (id: string, parentId: string | null, ordinal: number) =>
    rpcCall<{ ok: true }>("nodes.move_to", { id, parent_id: parentId, ordinal }),
  moveToRoot: (id: string) =>
    rpcCall<{ ok: true }>("nodes.move_to_root", { id }),
  convertToContainer: (id: string) =>
    rpcCall<{ ok: true }>("nodes.convert_to_container", { id }),
  restoreOutline: (projectId: string, snapshot: NodeRow[]) =>
    rpcCall<{ ok: true }>("nodes.restore_outline", { project_id: projectId, nodes: snapshot }),
  rename: (id: string, label: string, title: string) =>
    rpcCall<{ ok: true }>("nodes.rename", { id, label, title }),
  delete: (id: string) => rpcCall<{ ok: true }>("nodes.delete", { id }),
  moveUp: (id: string) => rpcCall<{ ok: true }>("nodes.move_up", { id }),
  moveDown: (id: string) => rpcCall<{ ok: true }>("nodes.move_down", { id }),
  setStatus: (id: string, status: NodeStatus) =>
    rpcCall<{ ok: true }>("nodes.set_status", { id, status }),
  /** Marks a scene as a flashback, or not. Containers are refused. */
  setFlashback: (id: string, flashback: boolean) =>
    rpcCall<{ ok: true }>("nodes.set_flashback", { id, flashback }),
};

export const stats = {
  today: (projectId: string) => rpcCall<WritingStatsToday>("stats.today", { project_id: projectId }),
  range: (projectId: string, fromDay: string, toDay: string) =>
    rpcCall<WritingStatsDay[]>("stats.range", { project_id: projectId, from_day: fromDay, to_day: toDay }),
  summary: (projectId: string) =>
    rpcCall<WritingStatsSummary>("stats.summary", { project_id: projectId }),
};

export const snapshots = {
  createManual: (nodeId: string, doc: string) =>
    rpcCall<Snapshot>("snapshots.create_manual", { node_id: nodeId, doc }),
  createAuto: (nodeId: string, doc: string) =>
    rpcCall<Snapshot | { skipped: true }>("snapshots.create_auto", { node_id: nodeId, doc }),
  listForNode: (nodeId: string) =>
    rpcCall<SnapshotEntry[]>("snapshots.list_for_node", { node_id: nodeId }),
  compareCurrent: (snapshotId: string) =>
    rpcCall<SnapshotCurrentComparison>("snapshots.compare_current", { snapshot_id: snapshotId }),
  restore: (snapshotId: string) =>
    rpcCall<NodeRow>("snapshots.restore", { snapshot_id: snapshotId }),
};

/** The BYOK summarizer (#135). */
export const summarizer = {
  usage: () => rpcCall<SummarizerUsage>("summarizer.usage"),
};

export const settings = {
  get: () => rpcCall<Settings>("settings.get"),
  set: (patch: SettingsPatch) => rpcCall<Settings>("settings.set", patch),
};

export const memory = {
  get: (projectId: string) => rpcCall<MemoryState>("memory.get", { project_id: projectId }),
  set: (scope: MemoryDocument["scope"], projectId: string, body: string) =>
    rpcCall<MemoryDocument>("memory.set", { scope, project_id: projectId, body }),
  archive: {
    list: (projectId: string) =>
      rpcCall<ArchivedNote[]>("memory.archive.list", { project_id: projectId }),
    restore: (projectId: string, id: string) =>
      rpcCall<MemoryDocument>("memory.archive.restore", { project_id: projectId, id }),
    remove: (projectId: string, id: string) =>
      rpcCall<{ ok: boolean }>("memory.archive.delete", { project_id: projectId, id }),
  },
};

/** The skills surface (#98). `list` returns BOTH scopes plus the diagnostics:
 *  a SKILL.md the writer broke by hand is never listed as a skill, because it
 *  must not reach a prompt, and must still be visible so it can be fixed.
 *
 *  `read` deliberately does not screen what it opens — that is the repair
 *  path, and a body over the cap cannot be trimmed by someone who cannot read
 *  it — while `write` does. `enabled` is optional on the way in: omitting it
 *  leaves a stored skill's flag alone and turns a new one on.
 *
 *  There is no rename. A skill's identity is (scope, work, name), which is
 *  what its version history is keyed on, so renaming through a write would
 *  strand every version under a name nothing on disk answers to. A rename is
 *  a delete plus a create. */
/** The work id a scoped call may carry. A writer-scope skill is global and
 *  the engine hard-refuses a work id on it (`agentskills.projectArg`), which
 *  means every caller would otherwise have to remember to blank the id it is
 *  already holding — the selected work does not stop being selected because
 *  the writer opened a writer-scope skill. #97 shipped that same
 *  `scope === … ? id : ""` by hand at every call site in MemorySection; here
 *  it lives once, in the wrapper, so no pane can forget it. */
const workIdFor = (scope: SkillScope, projectId: string) => (scope === "work" ? projectId : "");

export const skills = {
  list: (projectId: string) => rpcCall<SkillsListResult>("skills.list", { project_id: projectId }),
  read: (scope: SkillScope, projectId: string, name: string) =>
    rpcCall<Skill>("skills.read", { scope, project_id: workIdFor(scope, projectId), name }),
  write: (input: {
    scope: SkillScope;
    projectId: string;
    name: string;
    description: string;
    body: string;
    enabled?: boolean;
  }) =>
    rpcCall<SkillWriteResult>("skills.write", {
      scope: input.scope,
      project_id: workIdFor(input.scope, input.projectId),
      name: input.name,
      description: input.description,
      body: input.body,
      enabled: input.enabled,
    }),
  delete: (scope: SkillScope, projectId: string, name: string) =>
    rpcCall<SkillDeleteResult>("skills.delete", { scope, project_id: workIdFor(scope, projectId), name }),
  history: (scope: SkillScope, projectId: string, name: string, limit?: number) =>
    rpcCall<{ versions: SkillVersion[] }>("skills.history", {
      scope,
      project_id: workIdFor(scope, projectId),
      name,
      limit,
    }),
  restore: (id: string) => rpcCall<SkillWriteResult>("skills.restore", { id }),
  /** #119: names skill_snapshots remembers for this scope/work that have no
   *  file on disk — see OrphanedSkillsResult. Same "writer scope always,
   *  work scope only with a project id" rule as `list`. */
  orphaned: (projectId: string) => rpcCall<OrphanedSkillsResult>("skills.orphaned", { project_id: projectId }),
};

export interface BackupEntry {
  path: string;
  kind: "daily" | "pre_migration" | "recovery";
  size_bytes: number;
  created_at: number;
}

export interface BackupProject {
  id: string;
  title: string;
  word_count: number;
  updated_at: number;
  archived_at?: number;
}

export const backupApi = {
  createRecovery: () => rpcCall<{ path: string; format_version: number }>("backup.create_recovery"),
  list: () => rpcCall<{ backups: BackupEntry[] }>("backup.list"),
  peek: (path: string) => rpcCall<{ projects: BackupProject[] }>("backup.peek", { path }),
  /** Additive merge: the picked work comes back as a NEW project; the live
   *  library is never overwritten. The engine snapshots the library first. */
  restoreProject: (path: string, projectId: string, titleSuffix: string) =>
    rpcCall<{ project_id: string; title: string }>("backup.restore_project", {
      path,
      project_id: projectId,
      title_suffix: titleSuffix,
    }),
};




export const exportApi = {
  project: (projectId: string) =>
    rpcCall<ExportPayload>("export.project", { project_id: projectId }),
  node: (nodeId: string) =>
    rpcCall<ExportPayload>("export.node", { node_id: nodeId }),
  nodeText: (nodeId: string) =>
    rpcCall<ExportTextPayload>("export.nodeText", { node_id: nodeId }),
  /** The work, or a part of it, as a DOCX or TXT file (#383). */
  document: (req: ExportDocumentRequest) => rpcCall<ExportDocumentPayload>("export.document", req),
  /** Every project's companion transcript and remembered facts, in one
   *  markdown archive. Exists so the companion's removal does not take the
   *  writer's conversations with it. */
  companionHistory: () => rpcCall<ExportPayload>("export.companion_history"),
};

export const imports = {
  markdown: (fileName: string, content: string) =>
    rpcCall<ImportMarkdownResult>("imports.markdown", {
      file_name: fileName,
      content,
    }),
  preview: (fileName: string, content: string) =>
    rpcCall<ImportPreviewResult>("imports.preview", {
      file_name: fileName,
      content,
    }),
};

export const mcp = {
  status: () => rpcCall<McpStatus>("mcp.status"),
  enable: () => rpcCall<McpTokenResult>("mcp.enable"),
  disable: () => rpcCall<McpStatus>("mcp.disable"),
  regenerateToken: () => rpcCall<McpTokenResult>("mcp.regenerate_token"),
  activity: (limit?: number) => rpcCall<McpActivityEntry[]>("mcp.activity", { limit }),
};

export const providers = {
  list: () => rpcCall<ProviderStatus[]>("providers.list"),
  listModels: (provider: string) =>
    rpcCall<{ models: string[] }>("providers.list_models", { provider }),
  test: (provider: string) => rpcCall<{ ok: true }>("providers.test", { provider }),
  // Runs `claude update` on the Claude Code CLI Linetta uses. Takes as long as
  // the download does.
  updateCli: () => rpcCall<{ ok: true; version?: string }>("providers.update_cli"),
  /** What is left of a subscription's limits. Costs no tokens, but may start a
   *  CLI, so the engine caches it; `refresh` asks for a newer answer. */
  quota: (provider: string, refresh = false) => rpcCall<ProviderQuota>("providers.quota", { provider, refresh }),
};

export const imageProviders = {
  list: () => rpcCall<ImageProviderStatus[]>("image_providers.list"),
  listModels: (provider: string) =>
    rpcCall<{ models: string[] }>("image_providers.list_models", { provider }),
};

export const illustrations = {
  compose: (input: { project_id: string; entity_ids?: string[]; names?: string[]; scene: string; format?: IllustrationFormat }) =>
    rpcCall<IllustrationComposition>("illustrations.compose", input),
  /** Runs as long as the provider draws — about 30 s for Codex. */
  generate: (input: IllustrationGenerateInput) => rpcCall<IllustrationMeta>("illustrations.generate", input),
  list: (projectId: string) =>
    rpcCall<{ items: IllustrationMeta[]; count: number; bytes: number }>("illustrations.list", { project_id: projectId }),
  get: (id: string) => rpcCall<IllustrationMeta & { data_base64: string }>("illustrations.get", { id }),
  update: (id: string, caption: string) => rpcCall<IllustrationMeta>("illustrations.update", { id, caption }),
  delete: (id: string) => rpcCall<{ ok: boolean }>("illustrations.delete", { id }),
  /** node id → the picture that stands for that scene, episode or part. */
  representatives: (projectId: string) =>
    rpcCall<IllustrationRepresentatives>("illustrations.representatives", { project_id: projectId }),
  /** An empty illustrationId clears the node's picture. */
  setRepresentative: (nodeId: string, illustrationId: string) =>
    rpcCall<{ previous: string }>("illustrations.set_representative", { node_id: nodeId, illustration_id: illustrationId }),
  /** Earlier pictures of the work a new one of these characters is drawn
   *  from, best first (at most two). */
  suggestPrior: (projectId: string, characterIds: string[]) =>
    rpcCall<IllustrationMeta[]>("illustrations.suggest_prior", { project_id: projectId, character_ids: characterIds }),
};

/** Pictures agents asked for. Only approve draws, and it runs as long as
 *  the provider draws (like illustrations.generate). */
export const illustrationRequests = {
  list: (projectId: string, statuses?: IllustrationRequestStatus[]) =>
    rpcCall<IllustrationRequest[]>("illustration_requests.list", { project_id: projectId, statuses }),
  get: (id: string) => rpcCall<IllustrationRequest>("illustration_requests.get", { id }),
  approve: (id: string, edits: IllustrationRequestEdits) =>
    rpcCall<IllustrationRequest>("illustration_requests.approve", { id, ...edits }),
  reject: (id: string) => rpcCall<IllustrationRequest>("illustration_requests.reject", { id }),
};

export const codex = {
  loginStart: () => rpcCall<CodexLoginStart>("codex.login_start"),
  loginStatus: () => rpcCall<CodexStatus>("codex.login_status"),
  logout: () => rpcCall<{ ok: true }>("codex.logout"),
};

/** The Linetta trial (docs/plans/trial). Its credential is the Works
 *  connection below; status never fails, it says why in `state`. */
export const trial = {
  status: () => rpcCall<TrialStatus>("trial.status"),
};

/** Linetta Works publishing (Phase 3). Nothing here reaches the site until
 *  the writer connects: every call before that answers from this device. */
export const publishApi = {
  connectStart: (consented: boolean) =>
    rpcCall<PublishConnectStatus>("publish.connect_start", { consented }),
  connectStatus: () => rpcCall<PublishConnectStatus>("publish.connect_status"),
  /** Also abandons a connection attempt still waiting for the browser. */
  disconnect: () => rpcCall<{ ok: true }>("publish.disconnect"),
  workStatus: (projectId: string) =>
    rpcCall<PublishWorkStatus>("publish.work_status", { project_id: projectId }),
  upsertWork: (input: { project_id: string; blurb: string; serial_status: PublishSerialStatus; slug?: string }) =>
    rpcCall<PublishWorkView>("publish.work_upsert", input),
  /** nodeId may be the episode or any scene inside it. */
  publishEpisode: (nodeId: string) =>
    rpcCall<PublishResult>("publish.episode_publish", { node_id: nodeId }),
  setEpisodeVisibility: (projectId: string, nodeId: string, visibility: "public" | "private") =>
    rpcCall<PublishEpisodeView>("publish.episode_set_visibility", {
      project_id: projectId,
      node_id: nodeId,
      visibility,
    }),
  /** Whether the writer turned on publishing for a sheet (Works Phase 8). */
  sheetGet: (entityId: string) => rpcCall<{ published: boolean }>("publish.sheet_get", { entity_id: entityId }),
  /** Changes the choice only; sheetsSync sends it. */
  sheetSet: (entityId: string, published: boolean) =>
    rpcCall<{ published: boolean }>("publish.sheet_set", { entity_id: entityId, published }),
  /** An empty id clears the cover. */
  setCover: (projectId: string, illustrationId: string) =>
    rpcCall<{ cover_id: string }>("publish.cover_set", { project_id: projectId, illustration_id: illustrationId }),
  /** Chooses the picture as the cover and uploads it now, without the sheets. */
  publishCover: (projectId: string, illustrationId: string) =>
    rpcCall<PublishCoverView>("publish.cover_publish", { project_id: projectId, illustration_id: illustrationId }),
  /** Sends the chosen sheets and cover to the site. */
  sheetsSync: (projectId: string) => rpcCall<PublishSheetsStatus>("publish.sheets_sync", { project_id: projectId }),
  /** What agents are waiting for the writer to approve (#238). */
  approvalsPending: () => rpcCall<{ pending: PublishApprovalRequest[] }>("publish.approvals_pending"),
  /** The writer's answer to one request. Only the app can give it. */
  answerApproval: (id: string, approved: boolean) =>
    rpcCall<{ ok: true }>("publish.approval_answer", { id, approved }),
};

/** The private vault (Phase 11). A push or pull reports through the
 *  vault.progress notification and can run for minutes. */
/** What readers see on Linetta Works, read through the site's public search.
 *  Needs no account and sends nothing of the writer's. */
export const worksApi = {
  gallery: (query: { q?: string; genre?: string; page?: number }) =>
    rpcCall<WorksGalleryPage>("works.gallery", query),
  /** A cover as a data URL: the page loads pictures only from the app. */
  cover: (workId: string) => rpcCall<{ data_url: string }>("works.gallery_cover", { work_id: workId }),
};

export const vaultApi = {
  /** The primary sync target's overview, or one target's when named. */
  status: (target?: string) => rpcCall<VaultOverview>("vault.status", target ? { target } : undefined),
  workStatus: (projectId: string) => rpcCall<VaultWorkStatus>("vault.work_status", { project_id: projectId }),
  /** Without recovery_key this makes one and returns it, the only time it is
   *  ever shown; it is stored once the same call hands it back. replace swaps a
   *  different key this device holds. */
  setup: (input: { consented: boolean; recovery_key?: string; replace?: boolean; target?: string }) =>
    rpcCall<VaultSetupResult>("vault.setup", input),
  push: (projectId: string) => rpcCall<VaultPushResult>("vault.push", { project_id: projectId }),
  /** item_id reaches a work not yet on this device; revision 0 is the head. */
  pull: (input: { project_id?: string; item_id?: string; revision?: number; target?: string }) =>
    rpcCall<VaultPullResult>("vault.pull", input),
  /** title_suffix names the copy take_remote keeps, and is required for it. */
  resolveConflict: (input: { project_id: string; choice: "keep_local" | "take_remote"; title_suffix?: string }) =>
    rpcCall<VaultResolveResult>("vault.resolve_conflict", input),
  /** Removes the item and all its restore points from the server, for good. */
  deleteItem: (itemId: string) => rpcCall<{ ok: true }>("vault.delete_item", { item_id: itemId }),
  /** What can be carried, how large each category is here, and which are on. */
  items: () => rpcCall<VaultItems>("vault.items_get"),
  /** Leaves these categories out on every device, from the next upload on. */
  setItems: (omit: string[]) => rpcCall<VaultItems>("vault.items_set", { omit }),
};

/** Automatic sync on this device. A desktop build answers these; others refuse
 *  them, and every caller treats that as sync not being there. */
export const syncApi = {
  status: () => rpcCall<SyncStatus>("sync.status"),
  /** What turning it on would send. Reads this device alone. */
  preview: () => rpcCall<SyncPreview>("sync.preview"),
  setAuto: (enabled: boolean) => rpcCall<SyncStatus>("sync.set_auto", { enabled }),
  /** With a work, sends it without waiting for the edits to settle. */
  runNow: (projectId?: string) => rpcCall<SyncStatus>("sync.run_now", projectId ? { project_id: projectId } : {}),
  touch: (projectId: string) => rpcCall<{ ok: true }>("sync.touch", { project_id: projectId }),
  /** Opening takes a newer version first; closing sends the work. */
  setActive: (projectId: string, active: boolean) =>
    rpcCall<{ pulled: boolean; problem?: string }>("sync.set_active", { project_id: projectId, active }),
  targets: () => rpcCall<SyncTargets>("sync.targets"),
  /** A new two-way target takes the whole library first, so this can take a while. */
  setTargets: (primary: string, mirrors: string[]) => rpcCall<SyncTargets>("sync.set_targets", { primary, mirrors }),
  /** Takes everything a target holds that this library does not have. */
  restore: (target: string) => rpcCall<unknown>("sync.restore", { target }),
};

/** The built-in agent's loop (#93). Its panel is #95; these wrappers are the
 *  only way the renderer can reach agent.* today — a manual JSON-RPC call is
 *  the alternative until the panel calls them. */
export const agent = {
  /** selections: the passages the writer quoted from the manuscript;
   *  images: pictures attached to the message; intent "ask" makes it a
   *  question about the manuscript, answered with checked sources (#385). */
  run: (projectId: string, prompt: string, nodeId?: string, selections?: AgentSelection[], images?: AgentImage[], intent?: "ask" | "write") =>
    rpcCall<AgentRunResult>("agent.run", {
      project_id: projectId,
      node_id: nodeId,
      prompt,
      selections,
      images: images && images.length > 0 ? images : undefined,
      intent,
    }),
  cancel: (runId: string) => rpcCall<{ ok: true }>("agent.cancel", { run_id: runId }),
  /** A message sent while a turn runs. The engine injects it at the next safe
   *  point and answers with agent.steered; queued=false means no live run (or
   *  one already closing), so the caller keeps the text for a normal turn. */
  steer: (projectId: string, steerId: string, prompt: string, selections?: AgentSelection[]) =>
    rpcCall<AgentSteerResult>("agent.steer", { project_id: projectId, steer_id: steerId, prompt, selections }),
  history: (projectId: string, limit?: number) =>
    rpcCall<AgentHistoryRow[]>("agent.history", { project_id: projectId, limit }),
  status: (projectId: string) => rpcCall<AgentRunStatus>("agent.status", { project_id: projectId }),
  clear: (projectId: string) => rpcCall<{ ok: true }>("agent.clear", { project_id: projectId }),
  /** The panel's chips: the engine's MCP prompts, in the app's language and
   *  only those whose tools the agent has (#133). */
  prompts: () => rpcCall<{ prompts: AgentPrompt[] | null }>("agent.prompts"),
  /** How the independent review of each scene stands, against the prose it has
   *  now. Scenes with no review read not_run. */
  reviewStatus: (projectId: string, nodeIds: string[]) =>
    rpcCall<AgentReviewStatus[]>("agent.review_status", { project_id: projectId, node_ids: nodeIds }),
  /** What the agent's requests cost over the last `days` days (30 unset). */
  usage: (days?: number) => rpcCall<AgentUsageSummary>("agent.usage", { days }),
  /** Opens a new, empty conversation. The one being left stays in the list. */
  startFresh: (projectId: string) =>
    rpcCall<{ ok: true }>("agent.start_fresh", { project_id: projectId }),
  /** The work's conversations, the most recently used first. */
  conversations: (projectId: string) =>
    rpcCall<AgentConversation[]>("agent.conversations", { project_id: projectId }),
  /** Goes back to an earlier conversation: agent.history then reads it, and
   *  the next turn continues it. */
  openConversation: (projectId: string, conversationId: string) =>
    rpcCall<{ ok: true }>("agent.open_conversation", { project_id: projectId, conversation_id: conversationId }),
  /** Deletes one conversation for good. */
  deleteConversation: (projectId: string, conversationId: string) =>
    rpcCall<{ ok: true }>("agent.delete_conversation", { project_id: projectId, conversation_id: conversationId }),
  /** Reads the episode nodeId is in for what the work's record lacks, in the
   *  background, and proposes it into the inbox (#387). force reads scenes
   *  already read as they are. trigger marks a moment the app noticed: the
   *  engine runs only when the writer switched organizing on for it. */
  organize: (projectId: string, nodeId: string, force = false, trigger?: "leave" | "idle") =>
    rpcCall<OrganizeResult>("agent.organize", { project_id: projectId, node_id: nodeId, force, trigger }),
  /** Story World's AI button: one element's sheet, or without entityId the
   *  list. Runs in the background and only proposes; agent.world says how it
   *  ended. cancel(run_id) stops it. */
  worldEdit: (projectId: string, entityId: string | undefined, action: WorldAction, instruction?: string) =>
    rpcCall<WorldEditStart>("agent.world_edit", { project_id: projectId, entity_id: entityId, action, instruction }),
  // Exactly one of batchId/snapshotId is expected — an outline batch from
  // linetta_apply_story_ops, or a scene write/revise's pre-write snapshot
  // (#112). rpcCall drops the other since it stringifies as undefined.
  undo: (batchId?: string, snapshotId?: string) =>
    rpcCall<{ ok: true }>("agent.undo", { batch_id: batchId, snapshot_id: snapshotId }),
};

export const gitSync = {
  run: () => rpcCall<GitSyncResult>("git_sync.run"),
  init: () => rpcCall<GitSyncInitResult>("git_sync.init"),
};

export const opsStatus = {
  get: () => rpcCall<OpsStatus[]>("ops_status.get"),
  clearError: (jobName: string) =>
    rpcCall<{ ok: true }>("ops_status.clear_error", { job_name: jobName }),
};

export const diagnostics = {
  get: () => rpcCall<DiagnosticsSnapshot>("diagnostics.get"),
};

export const search = {
  query: (query: string, limit = 20) =>
    rpcCall<SearchResult[]>("search.query", { query, limit }),
};

export const manuscript = {
  /** mode: auto (words, and meaning when it is on), words, or meaning (#384). */
  search: (projectId: string, query: string, limit = 20, mode?: "auto" | "words" | "meaning") =>
    rpcCall<ManuscriptSearchHit[]>("manuscript.search", { project_id: projectId, query, limit, mode }),
  replacePreview: (projectId: string, query: string, replacement: string, nodeIds: string[] = []) =>
    rpcCall<ReplacePlan>("manuscript.replace_preview", {
      project_id: projectId,
      query,
      replacement,
      node_ids: nodeIds,
    }),
  replaceApply: (plan: ReplacePlan, candidateIds: string[]) =>
    rpcCall<ApplyReplaceResult>("manuscript.replace_apply", { plan, candidate_ids: candidateIds }),
};

export const contextual = {
  resolveTarget: (input: ResolveTargetInput) =>
    rpcCall<ContextTarget>("contextual.resolve_target", input),
  planChange: (input: ContextChangeInput) =>
    rpcCall<ContextChangePlan>("contextual.plan_change", input),
  applyChange: (plan: ContextChangePlan, selection: ApplyContextSelection) =>
    rpcCall<ApplyContextResult>("contextual.apply_change", { plan, selection }),
  checkConsistency: (input: ConsistencyInput) =>
    rpcCall<ConsistencyReport>("contextual.check_consistency", input),
};

export const entities = {
  list: (projectId: string) => rpcCall<Entity[]>("entities.list", { project_id: projectId }),
  search: (projectId: string, query: string, limit = 20) =>
    rpcCall<Entity[]>("entities.search", { project_id: projectId, query, limit }),
  get: (id: string) => rpcCall<Entity>("entities.get", { id }),
  create: (input: NewEntityInput) => rpcCall<Entity>("entities.create", input),
  update: (input: UpdateEntityInput) => rpcCall<Entity>("entities.update", input),
  delete: (id: string) => rpcCall<{ ok: true }>("entities.delete", { id }),
  scenes: (entityId: string) => rpcCall<SceneMention[]>("entities.scenes", { entity_id: entityId }),
};

export const mentions = {
  /** Links scenes written before their names were registered. */
  relinkPreview: (projectId: string) =>
    rpcCall<RelinkPreview>("mentions.relink_preview", { project_id: projectId }),
  relinkWork: (projectId: string, versions: Record<string, number>) =>
    rpcCall<RelinkResult>("mentions.relink_work", { project_id: projectId, versions }),
  listForNode: (nodeId: string) =>
    rpcCall<Entity[]>("mentions.list_for_node", { node_id: nodeId }),
};


export const threads = {
  create: (input: NewThreadInput) => rpcCall<Thread>("threads.create", input),
  list: (projectId: string, includeClosed = false) =>
    rpcCall<Thread[]>("threads.list", { project_id: projectId, include_closed: includeClosed }),
  get: (id: string) => rpcCall<Thread>("threads.get", { id }),
  update: (input: UpdateThreadInput) => rpcCall<Thread>("threads.update", input),
  close: (id: string) => rpcCall<Thread>("threads.close", { id }),
  reopen: (id: string) => rpcCall<Thread>("threads.reopen", { id }),
};

export const beats = {
  create: (input: NewBeatInput) => rpcCall<Beat>("beats.create", input),
  listByThread: (threadId: string) =>
    rpcCall<Beat[]>("beats.list_by_thread", { thread_id: threadId }),
  listByNode: (nodeId: string) =>
    rpcCall<Beat[]>("beats.list_by_node", { node_id: nodeId }),
  update: (input: UpdateBeatInput) => rpcCall<Beat>("beats.update", input),
  reorder: (threadId: string, ids: string[]) =>
    rpcCall<{ ok: true }>("beats.reorder", { thread_id: threadId, ids }),
  delete: (id: string) => rpcCall<{ ok: true }>("beats.delete", { id }),
};

export const notes = {
  create: (input: NewNoteInput) => rpcCall<Note>("notes.create", input),
  listForNode: (nodeId: string) =>
    rpcCall<Note[]>("notes.list_for_node", { node_id: nodeId }),
  listForProject: (projectId: string) =>
    rpcCall<Note[]>("notes.list_for_project", { project_id: projectId }),
  setResolved: (id: string, resolved: boolean) => rpcCall<Note>("notes.set_resolved", { id, resolved }),
  /** Records where the notes' passages stand after an edit. */
  move: (moved: Array<NotePosition & { id: string }>) => rpcCall<{ ok: true }>("notes.move", { notes: moved }),
  get: (id: string) => rpcCall<Note>("notes.get", { id }),
  update: (input: UpdateNoteInput) => rpcCall<Note>("notes.update", input),
  delete: (id: string) => rpcCall<{ ok: true }>("notes.delete", { id }),
};

export const facts = {
  list: (projectId: string, nodeId?: string) =>
    rpcCall<FactCard[]>("facts.list", nodeId ? { project_id: projectId, node_id: nodeId } : { project_id: projectId }),
  create: (input: NewFactInput) => rpcCall<FactCard>("facts.create", input),
  createFromUrl: (input: NewFactFromUrlInput) => rpcCall<FactCard>("facts.create_from_url", input),
  update: (input: UpdateFactInput) => rpcCall<FactCard>("facts.update", input),
  delete: (id: string) => rpcCall<{ ok: true }>("facts.delete", { id }),
};

/** Meaning search (#384): the model is fetched once when the writer switches
 *  it on, and each work's paragraphs are embedded on this device. */
export const semanticSearch = {
  status: (projectId?: string) =>
    rpcCall<SemanticStatus>("search.semantic_status", { project_id: projectId }),
  enable: () => rpcCall<SemanticStatus>("search.semantic_enable"),
  disable: (deleteModel = false) =>
    rpcCall<SemanticStatus>("search.semantic_disable", { delete_model: deleteModel }),
};

export const relationships = {
  createOne: (input: NewRelationshipInput) =>
    rpcCall<Relationship>("relationships.create_one", input),
  createPair: (input: NewRelationshipPairInput) =>
    rpcCall<Relationship[]>("relationships.create_pair", input),
  list: (projectId: string) =>
    rpcCall<Relationship[]>("relationships.list", { project_id: projectId }),
  /** How each relationship stands at the end of the story; with history,
   *  the rows a change ended too (#386). */
  listByEntity: (entityId: string, includeHistory = false) =>
    rpcCall<Relationship[]>("relationships.list_by_entity", { entity_id: entityId, include_history: includeHistory }),
  /** Turns a relationship, and its pair, into `label` from a scene on.
   *  Returns the new rows. */
  change: (input: ChangeRelationshipInput) =>
    rpcCall<Relationship[]>("relationships.change", input),
  /** The graph at an episode (1-based); without one, the episode nodeId is
   *  in, or the latest written. */
  graph: (projectId: string, at: { episode?: number; nodeId?: string } = {}) =>
    rpcCall<RelationshipGraph>("relationships.graph", { project_id: projectId, episode: at.episode, node_id: at.nodeId }),
  update: (input: UpdateRelationshipInput) =>
    rpcCall<Relationship>("relationships.update", input),
  /** `history` takes the whole relationship: every row it changed from, and their pairs. */
  delete: (id: string, history = false) => rpcCall<{ ok: true }>("relationships.delete", { id, history }),
};

export const plot = {
  spinePanel: (nodeId: string) =>
    rpcCall<PlotSpine>("plot.spine_panel", { node_id: nodeId }),
};


export const visuals = {
 getSheet: (entityId: string) => rpcCall<CharacterVisualSheet>("visuals.get_sheet", { entity_id: entityId }),
 setSheet: (sheet: Omit<CharacterVisualSheet, "updated_at">) => rpcCall<CharacterVisualSheet>("visuals.set_sheet", sheet),
 listImages: (entityId: string) => rpcCall<ReferenceImageMeta[]>("visuals.list_images", { entity_id: entityId }),
 getImage: (id: string) => rpcCall<ReferenceImageMeta & { data_base64: string }>("visuals.get_image", { id }),
 addImage: (input: { entity_id: string; mime: string; caption: string; data_base64: string }) => rpcCall<ReferenceImageMeta>("visuals.add_image", input),
 updateImage: (id: string, caption: string) => rpcCall<ReferenceImageMeta>("visuals.update_image", { id, caption }),
 deleteImage: (id: string) => rpcCall<{ ok: boolean }>("visuals.delete_image", { id }),
 getArtStyle: (projectId: string) => rpcCall<ArtStyle>("visuals.get_art_style", { project_id: projectId }),
 setArtStyle: (style: Omit<ArtStyle, "updated_at">) => rpcCall<ArtStyle>("visuals.set_art_style", style),
};

export const style = {
  getRules: (projectId: string) => rpcCall<StyleRulesState>("style.get_rules", { project_id: projectId }),
  setRules: (rules: Omit<StyleRules, "updated_at" | "anchor_version" | "writer_phrases" | "sentence_limit_source">) =>
    rpcCall<StyleRules>("style.set_rules", rules),
  /** This scene's dialogue pacing beside the style anchor's, computed live. */
  compare: (projectId: string, nodeId: string) =>
    rpcCall<StyleAnchorComparison>("style.compare", { project_id: projectId, node_id: nodeId }),
  /** The writer's default rules, under every work's own (#179). Only the app sets them. */
  getWriterRules: () => rpcCall<WriterStyleState>("style.get_writer_rules"),
  setWriterRules: (rules: Omit<WriterStyleRules, "updated_at">) =>
    rpcCall<WriterStyleRules>("style.set_writer_rules", rules),
  /** The writer's default style in prose (#182). Only the app sets it. */
  setWriterNotes: (notes: string) => rpcCall<{ notes: string }>("style.set_writer_notes", { notes }),
  /** An agent's proposal for the writer's default style (#183), waiting for approval. */
  getWriterDraft: () => rpcCall<StyleDraftState>("style.get_writer_draft"),
  approveWriterDraft: (body: string, mode: StyleApproveMode) =>
    rpcCall<{ notes: string }>("style.approve_writer_draft", { body, mode }),
  discardWriterDraft: () => rpcCall<{ ok: boolean }>("style.discard_writer_draft"),
  /** Checks one scene (or the scenes under a chapter) when nodeId is given, the whole work otherwise. */
  check: (projectId: string, nodeId?: string) =>
    rpcCall<StyleCheckResult>("style.check", { project_id: projectId, node_id: nodeId ?? "" }),
  getDraft: (projectId: string) => rpcCall<StyleDraftState>("style.get_draft", { project_id: projectId }),
  /** The writer's approval — the only way a draft becomes style notes. Returns the new notes. */
  approveDraft: (projectId: string, body: string, mode: StyleApproveMode) =>
    rpcCall<{ style_notes: string }>("style.approve_draft", { project_id: projectId, body, mode }),
  discardDraft: (projectId: string) => rpcCall<{ ok: boolean }>("style.discard_draft", { project_id: projectId }),
  /** The work's before/after correction examples, optionally of one status. */
  listCorrections: (projectId: string, status?: StyleCorrectionStatus) =>
    rpcCall<{ corrections: StyleCorrection[] }>("style.corrections.list", { project_id: projectId, status: status ?? "" })
      .then((r) => r.corrections),
  /** An example the writer wrote: approved at once. */
  addCorrection: (input: StyleCorrectionInput) => rpcCall<StyleCorrection>("style.corrections.add", input),
  /** The writer's decision on one example; there is no bulk form. */
  decideCorrection: (projectId: string, id: string, decision: "approve" | "reject" | "withdraw") =>
    rpcCall<StyleCorrection>("style.corrections.decide", { project_id: projectId, id, decision }),
  deleteCorrection: (projectId: string, id: string) =>
    rpcCall<{ ok: boolean }>("style.corrections.delete", { project_id: projectId, id }),
};

/** The writer's own direction (story-assist Phase 1): no MCP tool can write either. */
export const direction = {
  getFocus: (projectId: string) => rpcCall<FocusState>("direction.get_focus", { project_id: projectId }),
  /** Empty body clears the focus. The engine, not the caller, picks the anchor episode. */
  setFocus: (projectId: string, body: string) =>
    rpcCall<FocusState>("direction.set_focus", { project_id: projectId, body }),
  getSceneIntent: (nodeId: string) => rpcCall<SceneIntentState>("direction.get_scene_intent", { node_id: nodeId }),
  /** goal, keep and avoid all empty clears the scene's intent. */
  setSceneIntent: (nodeId: string, goal: string, keep: string[], avoid: string[]) =>
    rpcCall<SceneIntent>("direction.set_scene_intent", { node_id: nodeId, goal, keep, avoid }),
};

/** Continuity checks (story-assist Phase 2): engine-verified observations an agent recorded. */
/** The work's ledger and part arcs (internal/ledger). */
export const ledger = {
  list: (projectId: string) => rpcCall<LedgerState>("ledger.list", { project_id: projectId }),
  /** What is true at a scene, by the rule the agent's brief uses; without a
   *  scene, at the end of the story. */
  factsAt: (projectId: string, nodeId = "") =>
    rpcCall<LedgerState>("ledger.list", { project_id: projectId, current_at: nodeId }).then((state) => state.entries ?? []),
  /** The owed entries on the episode axis (#386 A); nodeId marks the open
   *  scene's episode. */
  timeline: (projectId: string, nodeId?: string, kinds?: LedgerKind[]) =>
    rpcCall<LedgerTimeline>("ledger.timeline", { project_id: projectId, node_id: nodeId, kinds }),
  /** Scenes whose current prose the settlement pass has not recorded yet. */
  pendingSettlement: (projectId: string) =>
    rpcCall<PendingSettlement>("ledger.pending_settlement", { project_id: projectId }),
  save: (entry: {
    id?: string; project_id?: string; kind?: LedgerKind; reach?: LedgerEntry["reach"]; subject?: string; body?: string;
    status?: LedgerStatus; answer?: string; attribute?: string; about?: string; value_num?: number; planted_node_id?: string;
  }) =>
    rpcCall<LedgerEntry>("ledger.save", entry),
  remove: (id: string) => rpcCall<{ ok: boolean }>("ledger.delete", { id }),
  setPinned: (id: string, pinned: boolean) =>
    rpcCall<LedgerEntry>("ledger.set_pinned", { id, pinned }),
  /** The work's scenes, and at the chosen one who knows which open secret. */
  knowsAt: (projectId: string, nodeId?: string) =>
    rpcCall<KnowsAt>("ledger.knows_at", { project_id: projectId, node_id: nodeId ?? "" }),
  /** Each event's elapsed counts and each age, scene by scene, with conflicts and jumps. */
  storyTime: (projectId: string) => rpcCall<StoryTime>("ledger.story_time", { project_id: projectId }),
  setArc: (arc: PartArc) => rpcCall<PartArc>("ledger.set_arc", {
    node_id: arc.node_id, role: arc.role, goal: arc.goal, tension: arc.tension,
  }),
};

type WriterNoteValues = Record<string, string>;
export const writerNotes = {
  list: (project_id: string) => rpcCall<WriterNoteValues>("writer_notes.list", { project_id }),
  set: (project_id: string, key: string, value: string) => rpcCall<{ ok: true }>("writer_notes.set", { project_id, key, value }),
};

export const continuity = {
  impactCheck: (project_id: string, kind: "ledger" | "fact", id: string) =>
    rpcCall<{ started: true }>("continuity.impact_check", { project_id, kind, id }),
  /** Compares scenes with no conversation behind them. Findings arrive in the list. */
  sampleCheck: (projectId: string, nodeId?: string) =>
    rpcCall<{ pairs: number }>("continuity.sample_check", { project_id: projectId, node_id: nodeId }),
  list: (projectId: string, nodeId?: string, statuses?: ContinuityStatus[]) =>
    rpcCall<{ checks: ContinuityCheck[] }>("continuity.list", {
      project_id: projectId,
      node_id: nodeId,
      statuses,
    }),
  setStatus: (observationId: string, status: ContinuityStatus) =>
    rpcCall<ContinuityObservation>("continuity.set_status", { observation_id: observationId, status }),
  delete: (observationId: string) =>
    rpcCall<{ ok: true }>("continuity.delete", { observation_id: observationId }),
  openCounts: (projectId: string) =>
    rpcCall<ContinuityOpenCounts>("continuity.open_counts", { project_id: projectId }),
};

/** The suggestions inbox (story-assist Phase 3): an agent's
 *  linetta_propose_story_ops candidates, and the writer's item-by-item
 *  accept/reject of them. Nothing here applies anything on its own except
 *  accept, which runs the chosen items through storyops. */
export const proposals = {
  list: (projectId: string, statuses?: SuggestionItemStatus[]) =>
    rpcCall<{ proposals: SuggestionBatch[] }>("proposals.list", { project_id: projectId, statuses }),
  accept: (projectId: string, itemIds: string[], edits?: Record<string, ProposalOp>) =>
    rpcCall<AcceptSuggestionsResult>("proposals.accept", { project_id: projectId, item_ids: itemIds, edits }),
  reject: (projectId: string, itemIds: string[]) =>
    rpcCall<{ ok: boolean }>("proposals.reject", { project_id: projectId, item_ids: itemIds }),
  pendingCount: (projectId: string) =>
    rpcCall<{ count: number }>("proposals.pending_count", { project_id: projectId }),
  extractionEstimate: (projectId: string) =>
    rpcCall<ExtractionEstimate>("proposals.extraction_estimate", { project_id: projectId }),
  extractionProgress: (projectId: string) =>
    rpcCall<ExtractionProgress>("proposals.extraction_progress", { project_id: projectId }),
  /** Reverts one purpose=forecast structural batch (AcceptSuggestionsResult's
   *  undo_batch_ids / SuggestionItem.undo_batch_id) — the outline, and any
   *  beat an add_beat item added onto a scene the batch created. */
  undo: (projectId: string, batchId: string) =>
    rpcCall<{ ok: boolean }>("proposals.undo", { project_id: projectId, batch_id: batchId }),
  /** Puts accepted field changes back, and the items back in the inbox. One
   *  whose field was edited since stays as it is, with the reason. */
  revertFields: (projectId: string, itemIds: string[]) =>
    rpcCall<AcceptSuggestionsResult>("proposals.revert_fields", { project_id: projectId, item_ids: itemIds }),
  /** Names the writer turned down, which a tidy-up may not propose (#387). */
  dismissed: (projectId: string) => rpcCall<{ names: DismissedName[] }>("proposals.dismissed", { project_id: projectId }),
  forgetDismissed: (projectId: string, kind: string, name: string) =>
    rpcCall<{ ok: true }>("proposals.forget_dismissed", { project_id: projectId, kind, name }),
};

/** "Where the story could go" (story-assist Phase 4): possible
 *  continuations an agent drafted with linetta_save_forecast, for the
 *  writer to compare. Select/clearSelection/delete are direct RPCs — no
 *  LLM turn. Never canon: see the Forecast type's own doc comment. */
export const forecast = {
  list: (projectId: string) =>
    rpcCall<{ forecasts: Forecast[] }>("forecast.list", { project_id: projectId }),
  // project_id scopes select/delete to the caller's own project (review
  // finding f2) — without it, a stale forecast_id left over from a project
  // the writer has since navigated away from could change or delete a
  // DIFFERENT project's forecast with no error at all.
  select: (projectId: string, forecastId: string, branchId: string) =>
    rpcCall<SelectForecastResult>("forecast.select", {
      project_id: projectId, forecast_id: forecastId, branch_id: branchId,
    }),
  clearSelection: (projectId: string) =>
    rpcCall<{ ok: boolean }>("forecast.clear_selection", { project_id: projectId }),
  delete: (projectId: string, forecastId: string) =>
    rpcCall<{ ok: boolean }>("forecast.delete", { project_id: projectId, forecast_id: forecastId }),
};
