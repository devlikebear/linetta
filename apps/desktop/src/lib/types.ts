// Mirrors engine/internal/project Project struct (JSON tag names).
export type LengthTarget = "flash" | "short" | "novella" | "novel" | "series";
export type DefaultPOV = "first" | "third_limited" | "omniscient";
export type OutlinePreset = "novel" | "webnovel";

export interface Project {
  id: string;
  title: string;
  genres: string[];
  length_target: LengthTarget;
  default_pov: DefaultPOV;
  style_notes: string;
  outline: string;
  outline_preset?: OutlinePreset;
  episode_char_target: number;
  /** The shortest and longest an episode may run under the work's basis; 0 or
   *  absent (an older engine) means no bound. */
  episode_char_min?: number;
  episode_char_max?: number;
  /** What a contest or serial site asks of the whole work; 0, false or
   *  absent means the work sets none (episode-length Phase 3). */
  submission_min_episodes?: number;
  submission_total_min?: number;
  submission_total_max?: number;
  submission_needs_synopsis?: boolean;
  /** How the work counts characters; scenes' and the work's word_count follow it. */
  char_count_basis?: CharCountBasis;
  synopsis: string;
  word_count: number;
  last_opened_node_id?: string;
  created_at: number;
  updated_at: number;
  archived_at?: number;
}

export interface UpdateProjectInput {
  id: string;
  title?: string;
  outline?: string;
  outline_preset?: OutlinePreset;
  episode_char_target?: number;
  episode_char_min?: number;
  episode_char_max?: number;
  submission_min_episodes?: number;
  submission_total_min?: number;
  submission_total_max?: number;
  submission_needs_synopsis?: boolean;
  char_count_basis?: CharCountBasis;
  synopsis?: string;
  style_notes?: string;
}

export type CharCountBasis = "with_spaces" | "without_spaces";

export interface NewProjectInput {
  title: string;
  genres: string[];
  length_target: LengthTarget;
  default_pov: DefaultPOV;
  outline_preset?: OutlinePreset;
}

export interface WritingStatsToday {
  chars_added: number;
}

export interface WritingStatsDay {
  day: string;
  chars_added: number;
}

export interface WritingStatsSummary {
  today: number;
  week_avg: number;
  total_days: number;
}

export interface ListProjectsParams {
  include_archived?: boolean;
  limit?: number;
}

// Mirrors engine/internal/node Node struct.
export type NodeKind = "container" | "leaf";
export type NodeStatus = "draft" | "revision" | "final" | "published";

export interface SearchResult {
  project_id: string;
  project_title: string;
  node_id: string;
  node_label: string;
  node_title: string;
  node_kind: NodeKind;
  preview: string;
  updated_at: number;
}

export interface ManuscriptSearchHit {
  node_id: string;
  breadcrumb: string;
  snippet: string;
  updated_at?: number;
  /** Where in the scene the match is: 1-based, inclusive, numbered like the
   * engine's style.Paragraphs. Absent when it could not be placed. */
  paragraph_from?: number;
  paragraph_to?: number;
}

export interface ReplaceCandidate {
  id: string;
  node_id: string;
  breadcrumb: string;
  before: string;
  after: string;
  occurrences: number;
  selected: boolean;
  preview_version: number;
}

export interface ReplacePlan {
  id?: string;
  project_id: string;
  query: string;
  replacement: string;
  candidates: ReplaceCandidate[];
  generated_at?: number;
}

export interface ApplyFailure {
  candidate_id: string;
  node_id?: string;
  breadcrumb?: string;
  reason: string;
  message: string;
}

export interface ApplyReplaceResult {
  applied: number;
  skipped: number;
  failures: ApplyFailure[];
  changed_node_ids: string[];
}

export type ContextChangeType = "rename" | "setting";

export interface ContextTarget {
  canonical_name: string;
  aliases?: string[];
  kind: string;
  entity_ids?: string[];
  fact_ids?: string[];
  relationship_ids?: string[];
}

export interface ResolveTargetInput {
  project_id: string;
  entity_id?: string;
  fact_id?: string;
  selected_text?: string;
  query?: string;
}

export interface ContextChangeInput extends ResolveTargetInput {
  type: ContextChangeType;
  old_terms?: string[];
  new_terms?: string[];
  review_only?: boolean;
  language?: string;
}

export interface MetadataCandidate {
  id: string;
  kind: string;
  target_id: string;
  label: string;
  before: string;
  after: string;
  selected: boolean;
}

export interface ReviewCandidate {
  id: string;
  kind: string;
  target_id: string;
  label: string;
  snippet: string;
  selected: boolean;
}

export interface ContextChangePlan {
  id: string;
  project_id: string;
  target: ContextTarget;
  type: ContextChangeType;
  old_terms: string[];
  new_terms: string[];
  metadata_candidates: MetadataCandidate[];
  manuscript_plans: ReplacePlan[];
  review_candidates: ReviewCandidate[];
  warnings?: string[];
}

export interface ApplyContextSelection {
  metadata_candidate_ids?: string[];
  manuscript_candidate_ids?: Record<string, string[]>;
}

export interface ApplyContextResult {
  metadata_applied: number;
  manuscript: ApplyReplaceResult;
  failures?: ApplyFailure[];
}

export interface ConsistencyInput {
  project_id: string;
  old_terms: string[];
  new_terms?: string[];
  changed_entity_ids?: string[];
  language?: string;
}

export interface ConsistencyIssue {
  severity: string;
  kind: string;
  node_id?: string;
  breadcrumb?: string;
  snippet?: string;
  message: string;
}

export interface ConsistencyReport {
  ok: boolean;
  issues: ConsistencyIssue[];
}

export interface NodeRow {
  id: string;
  project_id: string;
  parent_id?: string;
  ordinal: number;
  kind: NodeKind;
  label: string;
  title: string;
  content_doc?: string; // raw JSON string for leaves
  status: NodeStatus;
  word_count: number;
  content_version?: number;
  /** What the scene is meant to do; writing it does not overwrite this. */
  plan?: string;
  /** A flashback scene: its facts hold there only and story-order checks skip it. */
  flashback?: boolean;
  created_at: number;
  updated_at: number;
}

// Mirrors engine/internal/snapshot Snapshot struct.
export type SnapshotReason = "manual" | "autosave" | "companion-before" | "restore-before" | "replace-before" | "relink-before";

export interface Snapshot {
  id: string;
  node_id: string;
  content_doc: string;
  reason: SnapshotReason;
  created_at: number;
}

/** One version of a scene beside its text as it stands now, as numbered
 *  paragraphs. Mirrors snapshot.CurrentComparison. */
export interface SnapshotCurrentComparison {
  before_doc?: string;
  node_id: string;
  snapshot_id: string;
  reason: SnapshotReason;
  created_at: number;
  before: string[];
  after: string[];
}

// Mirrors engine/internal/entity Entity struct.
export type EntityKind = "character" | "place" | "item" | "concept";

export interface Entity {
  id: string;
  project_id: string;
  kind: EntityKind;
  name: string;
  aliases: string[];
  role: string;
  summary: string;
  attributes: Record<string, string>;
  created_at: number;
  updated_at: number;
}

export interface NewEntityInput {
  project_id: string;
  kind: EntityKind;
  name: string;
  role?: string;
}

export interface UpdateEntityInput {
  id: string;
  kind?: EntityKind;
  name?: string;
  aliases?: string[];
  /** Ledger entries about the old name to carry over to the new one. */
  rename_facts?: string[];
  role?: string;
  summary?: string;
  attributes?: Record<string, string>;
}

/** What rebuilding the appearance index would write, and the version each
 *  scene was at when it was counted. */
export interface RelinkPreview {
  scenes: number;
  links: number;
  versions: Record<string, number>;
}

export interface RelinkResult {
  scenes: number;
  links: number;
  /** Agreed scenes that had changed since and were left alone. */
  skipped: number;
  node_ids: string[];
}

export interface SceneMention {
  node_id: string;
  label: string;
}

export type ToneID =
  | "my"
  | "cool"
  | "sensory"
  | "dry"
  | "tense"
  | "lyrical"
  | "humor";

export type CompanionIntentKind =
  | "scene_write"
  | "scene_rewrite"
  | "scene_proofread"
  | "outline_mutation"
  | "generic_mutation"
  | "read_only"
  | "chat";

export type AIContextKey =
  | "current_scene"
  | "overview"
  | "synopsis"
  | "nearby_scenes"
  | "related_scenes"
  | "plot"
  | "entities"
  | "relationships"
  | "notes"
  | "project_meta"
  | "style_notes"
  | "facts"
  | "memories"
  | "references"
  | "direction";

export type AIContextSelection = Record<AIContextKey, boolean>;

export interface EngineStatus {
  ok: boolean;
  error: string | null;
  version: string | null;
  home: string | null;
  db_path: string | null;
  migration_version: number | null;
  migration_count: number | null;
}

export interface OpsStatus {
  job_name: string;
  last_started_at?: number;
  last_finished_at?: number;
  last_ok: boolean;
  last_error: string;
  metadata_json: string;
}

export interface DiagnosticsSnapshot {
  version: string;
  home: string;
  db_path: string;
  migration_version: number;
  migration_count: number;
  ops_status: OpsStatus[];
  unavailable_providers?: string[];
  git_sync_available?: boolean;
  mcp_available?: boolean;
  /** Whether this build has the built-in writing agent. False on mobile
   *  builds, where internal/agent is compiled out entirely — the panel must
   *  not offer a feature the engine cannot run. */
  agent_available?: boolean;
  /** False on builds that cannot publish to Linetta Works (iOS). */
  publish_available?: boolean;
  /** False on builds without the private vault (iOS). */
  vault_available?: boolean;
  /** False on builds whose folders the writer cannot reach (iOS): no sync
   *  folder to pick, no data or backup folder to open. */
  folders_available?: boolean;
  /** Whether this library ever held a companion message. Decides whether the
   *  backup section offers the transcript export — a library that never used
   *  the companion has nothing to export. */
  companion_history_exists?: boolean;
}

// Wire shape from ai.preview_context RPC. Mirrors engine PreviewCounts JSON.
// Mapped to ContextCounts (camelCase) inside the rpc client.
export interface ContextPreviewResponse {
  nearby_scenes: number;
  has_outline: boolean;
  has_synopsis: boolean;
  related_scenes: number;
  entities: number;
  relationships: number;
  plot_beats: number;
  notes: number;
  project_meta_fields: number;
  has_style_notes: boolean;
  sections?: ContextPreviewSectionResponse[];
  selected_item_count?: number;
  selected_char_count?: number;
  selected_token_estimate?: number;
  budget_token_estimate?: number;
}

export interface ContextPreviewSectionResponse {
  id: AIContextKey;
  label: string;
  present: boolean;
  selected: boolean;
  count: number;
  preview: string;
  char_count?: number;
  token_estimate?: number;
}

/** Camel-case context-payload counts surfaced by the FE. Wire shape is
 *  ContextPreviewResponse (snake_case); rpc.ts maps wire → camel. */
export interface ContextCounts {
  nearbyScenes: number;
  hasOutline: boolean;
  hasSynopsis: boolean;
  relatedScenes: number;
  entities: number;
  relationships: number;
  plotBeats: number;
  notes: number;
  projectMetaFields: number;
  hasStyleNotes: boolean;
}

export interface AIContextSection {
  id: AIContextKey;
  label: string;
  present: boolean;
  selected: boolean;
  count: number;
  preview: string;
  charCount: number;
  tokenEstimate: number;
}

/** Live state of the local MCP server that external agents connect to. */
export interface McpStatus {
  running: boolean;
  mode: string;
  port?: number;
  project_id?: string;
  token_set: boolean;
}

/** Enabling and regenerating both hand back the bearer token once: it is
 *  minted engine-side and settings.get redacts it forever after, so this is
 *  the only moment the pane can build a copyable client command. */
export interface McpTokenResult {
  token: string;
  status: McpStatus;
}

/** Detection result for one supported MCP client (#69). */
export interface McpClientStatus {
  id: string;
  installed: boolean;
  connected: boolean;
  config_path?: string | null;
  /** The client app is running now. Meaningful for clients that rewrite
   *  their own config while open (Claude Desktop) — connecting then is
   *  clobbered by the app's next internal save. */
  running?: boolean;
}

/** What a one-click connect did. */
export interface McpConnectOutcome {
  ok: boolean;
  /** "connected" | "already" */
  outcome: string;
  config_path?: string | null;
  backup_path?: string | null;
  detail?: string | null;
}

/** One recorded external tool call, shown in the activity list. */
/** What provider summaries have cost so far (#135). */
export interface SummarizerUsage {
  calls: number;
  input: number;
  output: number;
}

/** One kind of agent request on one model, summed (agent.usage). The cache
 *  fields are the provider's split: `cached` is part of `input`, `cache_read`
 *  and `cache_write` come on top of it. */
export interface AgentUsageRow {
  kind: string;
  provider: string;
  model: string;
  calls: number;
  input: number;
  output: number;
  cached: number;
  cache_read: number;
  cache_write: number;
}

/** What is left of one usage limit of a subscription (providers.quota). The
 *  limit is the account's, so use outside Linetta counts against it; `spent` is
 *  the part Linetta's agent knows of its own. */
export interface ProviderQuotaLimit {
  window_minutes: number;
  /** The models the limit covers, as the provider names them. Absent for a
   *  limit on all of them, and only those carry `spent`. */
  model?: string;
  /** The share left, 0 to 1. No provider says how many tokens that is. */
  remaining: number;
  /** Unix ms. Absent when the provider did not say. */
  resets_at?: number;
  /** Tokens Linetta's agent used in this window. */
  spent?: number;
}

/** No `limits` means there is nothing to show: no subscription, or an answer
 *  the engine could not get. */
export interface ProviderQuota {
  provider: string;
  /** Unix ms, 0 when nothing is known. */
  checked_at: number;
  limits: ProviderQuotaLimit[];
}

/** How one scene's independent review stands (agent.review_status). `state`
 *  is derived by the engine: a review of prose that has since changed reads
 *  `stale` whatever it said. `reason` explains `failed`/`skipped`. */
export type AgentReviewState = "not_run" | "pending" | "done" | "failed" | "stale" | "skipped";

export interface AgentReviewStatus {
  node_id: string;
  label: string;
  state: AgentReviewState;
  reason: string;
  findings: number;
  content_version: number;
  reviewed_version: number;
}

export interface AgentUsageSummary {
  since: number;
  rows: AgentUsageRow[];
}

export interface McpActivityEntry {
  id: string;
  at: number;
  tool: string;
  project_id?: string;
  target_id?: string;
  ok: boolean;
  detail?: string;
  /** Who called the tool: "agent" for Linetta's built-in writing agent,
   *  "external" for a client connected over the MCP port, "summarizer" for
   *  the background summarizer using the writer's provider. The engine stamps
   *  this from a static field on the tool deps, never from the wire, so an
   *  external client cannot claim to be the agent. */
  source?: string;
  /** Which agent turn the call belonged to. Only the built-in agent sets it. */
  run_id?: string;
}

export interface GitSyncResult {
  skipped: boolean;
  files_written: number;
  committed: boolean;
  pushed: boolean;
  message: string;
  error: string;
}

export interface FolderSyncResult {
  skipped: boolean;
  files_copied: number;
  message: string;
  error: string;
}

export interface GitSyncInitResult {
  skipped: boolean;
  already_repo: boolean;
  created: boolean;
  dir: string;
  error: string;
}

/** The providers the built-in agent can use (#90). "linetta-trial" is Linetta
 *  Works calling a model on the writer's behalf (docs/plans/trial): its key is
 *  the Works connection, and only consent is the writer's to set. Codex logs in with
 *  OAuth inside the app; the other three take an API key. "openai" is the
 *  OpenAI-compatible family — base_url points it at OpenRouter, Ollama, LM
 *  Studio. */
export type ProviderID =
  | "linetta-trial"
  | "openai-codex"
  | "anthropic"
  | "gemini-native"
  | "openai"
  | "claude-code"
  | "antigravity";
export type WebSearchProvider = "brave" | "perplexity";

export type AppLanguage = "ko" | "en" | "ja";

/** One provider's stored entry as settings.get shows it. The key itself never
 *  arrives — api_key_set says whether one is stored. */
export interface ProviderConfig {
  model?: string;
  /** The model the agent's background passes (self-review, settlement and
   *  the reviews after a turn) run on. Absent or "" means the same as model. */
  pass_model?: string;
  api_key_set?: boolean;
  base_url?: string;
  /** Per-provider data-sharing consent, epoch ms; absent or 0 means none. */
  consented_at?: number;
}

/** One provider's entry in a settings.set patch. An empty api_key deletes
 *  the stored key; consented_at 0 revokes. */
export interface ProviderPatch {
  model?: string;
  /** "" clears it back to "same as model". */
  pass_model?: string;
  base_url?: string;
  api_key?: string;
  consented_at?: number;
}

/** settings.agent_reasoning_effort: "" leaves the model's own default. */
export type AgentReasoningEffort = "" | "low" | "medium" | "high";

/** providers.list — where each provider stands. Never carries a secret. */
export interface ProviderStatus {
  id: ProviderID;
  /** "cli" is the Claude Code CLI: no key, the writer's own Claude login.
   *  "works" is the Linetta trial: the Linetta Works connection is the key. */
  auth: "oauth" | "api_key" | "cli" | "works";
  active: boolean;
  /** For "cli", whether the binary was found — not whether it is signed in. */
  configured: boolean;
  consented: boolean;
  model?: string;
  /** See ProviderConfig.pass_model. */
  pass_model?: string;
  base_url?: string;
  /** Where the Claude Code CLI was found; absent when it was not. */
  cli_path?: string;
}

/** The providers that can draw illustrations. Their key or login is the
 *  agent provider's; their consent and model are their own. */
export type ImageProviderID = "openai-codex" | "gemini-native";

/** One image provider's stored entry. Never holds a credential. */
export interface ImageProviderConfig {
  model?: string;
  /** Image consent, epoch ms; absent or 0 means none. Not the agent's. */
  consented_at?: number;
}

export interface ImageProviderPatch {
  model?: string;
  consented_at?: number;
}

/** image_providers.list — where each image provider stands. */
export interface ImageProviderStatus {
  id: ImageProviderID;
  active: boolean;
  /** The agent provider's key or login exists. */
  configured: boolean;
  consented: boolean;
  model?: string;
}

export type IllustrationAspect = "square" | "portrait" | "landscape";
export type IllustrationFormat = "single" | "four_panel";

/** One stored illustration, without its bytes. */
export interface IllustrationMeta {
  id: string;
  project_id: string;
  source_node_id?: string;
  caption: string;
  /** Exactly what was sent to the provider. */
  prompt: string;
  provider: string;
  model: string;
  mime: string;
  width: number;
  height: number;
  byte_size: number;
  created_at: number;
  /** The scenes that show the picture, from illustrations.list. */
  used_in?: Array<{ node_id: string; label: string; title?: string }>;
}

/** What an agent asked to have drawn (illustration Phase 4). Nothing is
 *  drawn until the writer approves it on a card. */
export type IllustrationRequestPurpose = "insert" | "representative" | "gallery";
export type IllustrationRequestStatus = "pending" | "generating" | "done" | "rejected" | "failed" | "cancelled";

export interface IllustrationRequest {
  id: string;
  project_id: string;
  /** The scene (insert) or the scene/episode (representative). */
  target_node_id?: string;
  purpose: IllustrationRequestPurpose;
  prompt: string;
  character_ids: string[];
  include_references: boolean;
  /** Earlier gallery pictures sent along, as the agent chose them or as the
   *  engine suggested when the request was left. Absent on older rows. */
  prior_illustration_ids?: string[];
  aspect: IllustrationAspect;
  caption: string;
  /** The agent's one line to the writer. */
  note: string;
  source: "agent" | "external";
  status: IllustrationRequestStatus;
  illustration_id?: string;
  /** Set once the drawing went where the purpose said. */
  placed_at?: number;
  error?: string;
  created_at: number;
  decided_at?: number;
}

/** illustrations.representatives: node id → the picture that stands for it. */
export type IllustrationRepresentatives = Record<string, string>;

/** What the writer changed on the card before drawing. */
export interface IllustrationRequestEdits {
  prompt?: string;
  aspect?: IllustrationAspect;
  caption?: string;
  include_references?: boolean;
  /** Earlier gallery pictures sent along (illustrations.suggest_prior). */
  prior_illustration_ids?: string[];
}

/** illustrations-changed's payload: a request was left, decided, drawn or
 *  failed. node_ids are scenes a drawing was put into. */
export interface IllustrationsChangedPayload {
  project_id: string;
  request_id: string;
  status: IllustrationRequestStatus;
  node_ids?: string[];
}

/** illustrations.compose — the prompt for the writer to read before drawing. */
export interface IllustrationComposition {
  prompt: string;
  negative_prompt: string;
  format: IllustrationFormat;
  characters: Array<{ entity_id: string; name: string }>;
  reference_image_ids: string[];
  missing_sheets: string[];
}

export interface IllustrationGenerateInput {
  project_id: string;
  source_node_id?: string;
  prompt: string;
  character_ids?: string[];
  include_references?: boolean;
  /** Earlier gallery pictures sent after the characters' references, so a
   *  face drawn once is drawn the same way again. At most two. */
  prior_illustration_ids?: string[];
  aspect?: IllustrationAspect;
  caption?: string;
}

/** publish.connect_status — Linetta Works connection. Never carries the
 *  token or the pairing secret. */
export type PublishConnectState = "disconnected" | "waiting" | "connected" | "failed";

/** Why the last connection attempt did not end connected. "revoked" is the
 *  site refusing a stored token: the writer removed this device on the web. */
export type PublishFailureReason =
  | "denied"
  | "expired"
  | "network"
  | "claimed"
  | "store"
  | "failed"
  | "revoked";

export interface PublishConnectStatus {
  state: PublishConnectState;
  /** Shown while waiting; the browser shows the same code. */
  confirm_code?: string;
  verify_url?: string;
  /** Epoch ms the pairing expires at. */
  expires_at?: number;
  pen_name?: string;
  handle?: string;
  site_url: string;
  failure_reason?: PublishFailureReason;
}

/** trial.status — where this device's Linetta Works account stands in the
 *  Linetta trial. The site reports the first four; the engine adds
 *  not_connected (no Works connection, the site was not asked) and
 *  unreachable (no answer). Token counts are 0 unless the site answered. */
export type TrialState =
  | "not_started"
  | "available"
  | "exhausted"
  | "paused"
  | "not_connected"
  | "unreachable";

export interface TrialStatus {
  state: TrialState;
  granted_tokens: number;
  used_tokens: number;
  remaining_tokens: number;
}

/** An episode's publishing state, the site's status combined with whether the
 *  local text still matches what was sent. */
export type PublishEpisodeState =
  | "unpublished"
  | "public"
  | "modified"
  | "pending"
  | "rejected"
  | "needs_review"
  | "private"
  | "site_only";

export type PublishSerialStatus = "ongoing" | "completed";

export interface PublishEpisodeView {
  node_id: string;
  label: string;
  title: string;
  ordinal?: number;
  /** The scenes the episode is made of. */
  leaf_ids?: string[];
  char_count: number;
  empty?: boolean;
  /** Pictures that go up with the episode. */
  illustrations?: number;
  state: PublishEpisodeState;
  /** The local text differs from the site's, whatever the state. */
  modified?: boolean;
  number?: number;
  url?: string;
  remote_status?: string;
  moderation_reason?: string;
  published_at?: string;
}

export interface PublishWorkView {
  url: string;
  slug: string;
  blurb: string;
  serial_status: PublishSerialStatus;
  visibility?: string;
}

/** publish.work_status */
export interface PublishWorkStatus {
  project_id: string;
  connected: boolean;
  registered: boolean;
  /** The site could not be reached; the remote half is the saved copy. */
  offline?: boolean;
  last_synced_at?: number;
  work?: PublishWorkView;
  episodes: PublishEpisodeView[];
  site_only: PublishEpisodeView[];
  sheets: PublishSheetsStatus;
}

/** A sheet or the cover as the site has it. The state uses the episode
 *  states that apply: public, pending, rejected, needs_review. */
export interface PublishSheetView {
  entity_id: string;
  kind: EntityKind;
  name: string;
  state: PublishEpisodeState;
  moderation_reason?: string;
}

/** Something an agent asked to put on Linetta Works, waiting for the
 *  writer (#238). The engine holds the agent's call until it is answered,
 *  withdrawn, or expires_at passes. */
export interface PublishApprovalRequest {
  id: string;
  kind: "register_work" | "publish_episode" | "publish_cover" | "episode_visibility" | "work_visibility" | "remove_cover";
  project_id: string;
  work_title: string;
  node_id?: string;
  episode_title?: string;
  /** Already on the site: this would replace what readers see. */
  republish?: boolean;
  /** Every episode, when publish_episode or episode_visibility covers
   *  several on one answer; node_id, episode_title and
   *  republish are then absent. */
  episodes?: { node_id: string; title: string; republish?: boolean }[];
  blurb?: string;
  serial_status?: PublishSerialStatus;
  illustration_id?: string;
  /** What episode_visibility or work_visibility switches to. */
  visibility?: "public" | "private";
  /** "agent" is the built-in panel; "external" is an MCP client. */
  source: "agent" | "external";
  /** The name an external client gave itself. Its own claim, not verified. */
  client?: string;
  /** Unix milliseconds. */
  expires_at: number;
}

export interface PublishCoverView {
  illustration_id: string;
  state: PublishEpisodeState;
  moderation_reason?: string;
}

/** Sheets and the cover (Works Phase 8): the writer's choices always, the
 *  site's half only when remote is true. */
export interface PublishSheetsStatus {
  chosen: number;
  cover_id?: string;
  remote: boolean;
  sheets: PublishSheetView[];
  cover?: PublishCoverView;
}

/** publish.episode_publish */
export interface PublishResult {
  created: boolean;
  episode: PublishEpisodeView;
}

/** codex.login_start — the address the shell opens in the OS browser. */
export interface CodexLoginStart {
  auth_url: string;
}

/** codex.login_status — never carries a token, only who is signed in. */
export interface CodexStatus {
  logged_in: boolean;
  email?: string;
  account_id?: string;
  /** id_token expiry, epoch seconds. */
  expires_at?: number;
  /** True when the most recent attempt ended in a failure — the issuer
   *  refused the exchange, or the credential could not be written — rather
   *  than the writer still being out in the browser. Never true alongside
   *  logged_in. The next login_start clears it. */
  login_failed?: boolean;
}

/** agent.run — the turn id; progress arrives as agent.* notifications (#93). */
export interface AgentRunResult {
  run_id: string;
}

/** A passage quoted from the manuscript with an agent message, and the scene
 *  it was cut from. */
export interface AgentSelection {
  node_id: string;
  text: string;
}

/** agent.steer — queued=false is not an error: the run is gone or closing. */
export interface AgentSteerResult {
  run_id: string;
  queued: boolean;
}

/** agent.steered — a queued steer reached the model's conversation. */
export interface AgentSteeredEvent {
  run_id: string;
  project_id: string;
  seq?: number;
  steer_id: string;
  text: string;
}

/** A picture attached to an agent message. The engine checks the bytes and
 *  takes at most four, 5 MB each. */
export interface AgentImage {
  mime: string;
  data_base64: string;
}

/** One choice on an agent's question card. */
export interface AgentAskOption {
  label: string;
  description?: string;
  recommended?: boolean;
}

export interface AgentAskQuestion {
  header: string;
  question: string;
  multi_select?: boolean;
  options: AgentAskOption[];
}

/** One source linetta_cite_sources checked against the manuscript (#385).
 *  Mirrors mcphost.CitedSource (tools_cite.go). The quote was found in those
 *  paragraphs, numbered as the engine numbers them (style.Paragraphs). */
export interface AgentCitation {
  /** What the reply cites it by: [1] is n=1. */
  n: number;
  node_id: string;
  /** Stored outline labels, e.g. "1부 / 12화 / 씬 3"; translate for display. */
  breadcrumb: string;
  scene_title?: string;
  paragraph_from: number;
  paragraph_to: number;
  quote: string;
}

/** The card linetta_ask_writer left on its tool line. Mirrors agent.askCard
 *  (ask.go). */
export interface AgentAsk {
  questions: AgentAskQuestion[];
}

/** agent.status — the turn running for a work, if any. What a panel that
 *  mounts mid-turn rejoins it from: `seq` is the last agent.* event the turn
 *  had emitted, `text` the reply streamed so far that is not yet a transcript
 *  row, `tool` the tool it is inside. Mirrors agent.RunStatus (runs.go). */
/** One chip in the agent panel: an MCP prompt (#133), resolved to the
 *  sentence it puts in the composer. An external client lists the same
 *  prompts as slash commands. */
export interface AgentPrompt {
  name: string;
  title: string;
  text: string;
  /** Where the panel shows it: "start", "followup", "longform". */
  slots: string[];
}

export interface AgentRunStatus {
  running: boolean;
  run_id?: string;
  started_at?: number;
  seq: number;
  text?: string;
  tool?: string;
}

/** agent.conversations — one of a work's conversations with the agent. The id
 *  "" is a real one: the work's first. */
export interface AgentConversation {
  id: string;
  /** How the writer's first message begins. */
  title: string;
  /** How the first reply begins. */
  excerpt?: string;
  started_at: number;
  updated_at: number;
  /** The one the panel is showing. */
  open?: boolean;
}

/** agent.history — one row of the built-in agent's transcript (#93). Shape
 *  is the panel's projection of companion.HistoryMessage, not the engine's
 *  internal row (see agentHistoryRow in engine/internal/engineapp). */
export interface AgentHistoryRow {
  id: string;
  project_id: string;
  node_id?: string;
  node_label?: string;
  run_id?: string;
  role: string;
  status: string;
  content: string;
  created_at: number;
  /** The first message the model still gets. Set only when earlier messages
   *  no longer go to it. */
  replay_start?: boolean;
}

export type ThemePreference = "system" | "light" | "dark";
/** Which set of colours the UI uses. Orthogonal to ThemePreference,
 *  which picks the light or dark end of whichever set is active.
 *  "hanji" is the default; "paper" is the original burnt-sienna palette. */
export type PalettePreference = "hanji" | "paper" | "bone" | "press";
export type PlatformProfileId = "plain" | "munpia" | "series" | "joara";

/** A saved length rule applied to a work in one step: the basis a site or
 *  contest counts in, one episode's target length under it, and the bounds
 *  ("5,000자 이상", "4,500~5,500자"; 0 or absent = none). */
export interface CharCountPreset {
  id: string;
  name: string;
  char_count_basis: CharCountBasis;
  episode_char_target: number;
  episode_char_min?: number;
  episode_char_max?: number;
}

/** One switchable tool group's share of the budget: how many tools it adds
 *  and how many bytes of tool schema they cost in every request. Reported
 *  whether or not the group is currently on, because the writer deciding
 *  about a switch needs the price of the thing they would be giving up. */
export interface ToolBudgetGroup {
  tools: number;
  bytes: number;
}

/** What the built-in agent's tool set costs right now (#99). `tools` and
 *  `bytes` are the totals with the writer's switches as they stand; `memory`
 *  and `skills` are what each group costs when it is on. Every number is
 *  measured engine-side from the tools it would actually register. */
export interface ToolBudget {
  visual_writes?: ToolBudgetGroup;
  tools: number;
  bytes: number;
  memory: ToolBudgetGroup;
  skills: ToolBudgetGroup;
  /** story-assist Phase 2: linetta_report_continuity's group. */
  review: ToolBudgetGroup;
}

export interface Settings {
  language: AppLanguage;
  /** Widened past ProviderID on purpose: settings.get returns whatever the
   *  file on disk says, and a library written by 1.0 still carries a retired
   *  id such as "claude-code-cli" or "openrouter". The engine deliberately
   *  leaves those untouched rather than rewriting someone's settings.json, so
   *  the type must not promise more than the engine guarantees. Use
   *  `providers.list` for the ids this build can actually drive. */
  provider: ProviderID | (string & {});
  providers?: Record<string, ProviderConfig>;
  /** Absent or "" while illustration drawing is off. */
  image_provider?: ImageProviderID | "";
  image_providers?: Record<string, ImageProviderConfig>;
  typewriter_default: boolean;
  focus_default: boolean;
  theme: ThemePreference;
  palette: PalettePreference;
  editor_font_size: number;
  editor_line_height: number;
  copy_profile: PlatformProfileId;
  git_sync_dir: string;
  git_sync_commit_template: string;
  folder_sync_dir: string;
  folder_sync_enabled: boolean;
  backup_dir: string;
  safety_checklist_dismissed: boolean;
  onboarding_tour_enabled: boolean;
  onboarding_tour_seen_version: string;
  ai_data_sharing_consent_version?: number;
  ai_data_sharing_consented_at?: number;
  web_search_provider: WebSearchProvider;
  web_search_api_key: string;
  web_search_api_key_set?: boolean;
  mcp_mode?: string;
  mcp_port?: number;
  mcp_project_id?: string;
  mcp_consent_version?: number;
  mcp_consented_at?: number;
  /** Presence flag only — the token itself never reaches the renderer here. */
  mcp_token_set?: boolean;
  /** The agent's self-improvement pass after a working turn (#98). Optional
   *  because a settings payload from an older engine simply omits it; every
   *  reader must treat "missing" as the default, which is ON. */
  agent_self_review_enabled?: boolean;
  /** Off unless the writer turns it on: it sends finished scenes to the model again. */
  agent_episode_review_enabled?: boolean;
  /** On unless the writer turns it off: approved correction examples in the story brief. */
  agent_style_corrections_enabled?: boolean;
  /** On unless the writer turns it off: the agent may fix a flagged span when asked to. */
  agent_review_rewrite_enabled?: boolean;
  /** Off unless the writer turns it on (#135): long scenes go to the provider to be summarized. */
  summarizer_provider_enabled?: boolean;
  agent_settlement_enabled?: boolean;
  agent_impact_review_enabled?: boolean;
  /** Organizing on its own (#387): off unless the writer turns it on. */
  agent_organize_enabled?: boolean;
  /** When: leaving an episode (default), a long rest, or only on request. */
  agent_organize_trigger?: "leave" | "idle" | "manual" | "";
  /** Phrases to keep out of every work. */
  style_avoid_phrases?: string[];
  /** The writer's own length presets (#239); the built-in ones live in the app. */
  char_count_presets?: CharCountPreset[];
  /** How many tool calls one turn of the built-in agent may execute before
   *  it is stopped and asked to say how far it got. Missing (an older
   *  engine) means the default, 48. */
  agent_max_tool_calls?: number;
  /** How many characters of earlier conversation each turn resends. 0 lets
   *  the engine choose for the provider; missing (an older engine) means the
   *  same. */
  agent_history_budget?: number;
  /** How hard the agent's model thinks before answering. "" or missing is
   *  the model's own default. */
  agent_reasoning_effort?: AgentReasoningEffort;
  /** The writer's tool budget (#99): whether the memory tool and the two
   *  skills tools are offered to any agent at all. Both optional and both
   *  default ON, so — like agent_self_review_enabled above — every reader
   *  must treat "missing" as on and test `!== false`, never truthiness. */
  visual_write_tools_disabled?: boolean;
  memory_tools_enabled?: boolean;
  skill_tools_enabled?: boolean;
  /** story-assist Phase 2: linetta_report_continuity and later phases'
   *  additions to it. Optional, default ON, same read rule as the two above. */
  review_tools_enabled?: boolean;
  /** What that tool set costs, measured by the engine from the tools it would
   *  actually register — never a table maintained here, which is how the site's
   *  tool counts drifted. Absent on a build that cannot measure it (mobile),
   *  so the pane draws the switches without the numbers rather than inventing
   *  any. */
  tool_budget?: ToolBudget;
  /** Provider ids whose pre-1.0 plaintext `api_key` is still sitting in
   *  settings.json because the engine had nowhere to move it (#113). Derived
   *  at load time and never persisted, so it is absent on every healthy
   *  install and on any engine older than the fix. */
  legacy_plaintext_providers?: string[];
  /** The same, for the web-search key. */
  legacy_plaintext_web_search?: boolean;
  /** Why the move failed: "unsupported" (this platform has no secret store at
   *  all — Linux today) or "error" (it has one and it refused, e.g. a locked
   *  Keychain). The two need different sentences. */
  legacy_plaintext_reason?: "unsupported" | "error" | (string & {});
  /** The settings.json holding them, so the notice can name the file. */
  legacy_plaintext_path?: string;
}

export interface SettingsPatch {
  language?: AppLanguage;
  provider?: ProviderID;
  providers?: Record<string, ProviderPatch>;
  /** "" turns illustration drawing off. */
  image_provider?: ImageProviderID | "";
  image_providers?: Record<string, ImageProviderPatch>;
  typewriter_default?: boolean;
  focus_default?: boolean;
  theme?: ThemePreference;
  palette?: PalettePreference;
  editor_font_size?: number;
  editor_line_height?: number;
  copy_profile?: PlatformProfileId;
  git_sync_dir?: string;
  git_sync_commit_template?: string;
  folder_sync_dir?: string;
  folder_sync_enabled?: boolean;
  safety_checklist_dismissed?: boolean;
  onboarding_tour_enabled?: boolean;
  onboarding_tour_seen_version?: string;
  ai_data_sharing_consent_version?: number;
  ai_data_sharing_consented_at?: number;
  web_search_provider?: WebSearchProvider;
  web_search_api_key?: string;
  mcp_mode?: string;
  mcp_port?: number;
  mcp_project_id?: string;
  mcp_consent_version?: number;
  mcp_consented_at?: number;
  agent_self_review_enabled?: boolean;
  /** Off unless the writer turns it on: it sends finished scenes to the model again. */
  agent_episode_review_enabled?: boolean;
  agent_style_corrections_enabled?: boolean;
  agent_review_rewrite_enabled?: boolean;
  /** Off unless the writer turns it on (#135): long scenes go to the provider to be summarized. */
  summarizer_provider_enabled?: boolean;
  agent_settlement_enabled?: boolean;
  agent_impact_review_enabled?: boolean;
  /** Organizing on its own (#387): off unless the writer turns it on. */
  agent_organize_enabled?: boolean;
  /** When: leaving an episode (default), a long rest, or only on request. */
  agent_organize_trigger?: "leave" | "idle" | "manual" | "";
  /** Phrases to keep out of every work. */
  style_avoid_phrases?: string[];
  /** The writer's own length presets (#239); the built-in ones live in the app. */
  char_count_presets?: CharCountPreset[];
  agent_max_tool_calls?: number;
  agent_history_budget?: number;
  agent_reasoning_effort?: AgentReasoningEffort;
  visual_write_tools_disabled?: boolean;
  memory_tools_enabled?: boolean;
  skill_tools_enabled?: boolean;
  review_tools_enabled?: boolean;
  /** Deletes the plaintext keys the engine could not migrate out of
   *  settings.json (#113). Destructive and one-way — where there is no secret
   *  store the file is the only place those keys exist — so it is only ever
   *  sent from a button the writer pressed. */
  clear_legacy_plaintext_keys?: boolean;
}

export interface SnapshotEntry {
  id: string;
  reason: SnapshotReason;
  created_at: number;
  doc_preview: string;
  /** Reads exactly like the scene does now. */
  same_as_current?: boolean;
  /** The next older version already holds this text. */
  same_as_older?: boolean;
}

export interface ExportPayload {
  markdown: string;
  suggested_filename: string;
}

/** What the export dialog writes (#383). Markdown goes through
 *  export.project / export.node; the other two through export.document. */
export type ExportFormat = "docx" | "hwpx" | "txt" | "md";

/** export.document's layout choices. Mirrors export.DocumentOptions
 *  (engine/internal/export/document.go); a field left out takes the engine's
 *  default. */
export interface ExportDocumentOptions {
  font?: string;
  size_pt?: number;
  line_spacing_pct?: number;
  first_line_indent?: boolean;
  page_break_per_episode?: boolean;
  headings?: boolean;
  scene_break?: string;
  illustrations?: boolean;
  /** DOCX and HWPX: the pictures themselves; one that cannot go in is a
   *  placeholder, counted in pictures_left_out. */
  illustration_images?: boolean;
  cover?: boolean;
  contents?: boolean;
}

export interface ExportDocumentRequest {
  project_id: string;
  node_id?: string;
  format: "docx" | "hwpx" | "txt";
  options?: ExportDocumentOptions;
  /** Count only: scenes and characters, no file. */
  preview?: boolean;
}

export interface ExportDocumentPayload {
  /** Empty on a preview. */
  bytes_base64?: string;
  suggested_filename?: string;
  mime?: string;
  scenes: number;
  /** In the work's own character count basis. */
  chars: number;
  pictures_left_out?: number;
}

export interface ExportTextPayload {
  text: string;
  char_count: number;
}

export interface ImportMarkdownResult {
  project_id: string;
  container_count: number;
  leaf_count: number;
  warnings: string[];
}

export interface ImportPreviewNode {
  label: string;
  kind: "container" | "leaf";
  children?: ImportPreviewNode[];
}

export interface ImportPreviewResult {
  title: string;
  container_count: number;
  leaf_count: number;
  warnings: string[];
  roots: ImportPreviewNode[];
}

// Mirrors engine/internal/thread Thread struct.
export interface Thread {
  id: string;
  project_id: string;
  name: string;
  color: string;
  summary: string;
  closed_at?: number;
}

export interface NewThreadInput {
  project_id: string;
  name: string;
  color?: string;
}

export interface UpdateThreadInput {
  id: string;
  name?: string;
  color?: string;
  summary?: string;
}

// Mirrors engine/internal/beat Beat struct.
export interface Beat {
  id: string;
  thread_id: string;
  node_id?: string;
  ordinal: number;
  label: string;
  description: string;
  intensity: number;
}

export interface NewBeatInput {
  thread_id: string;
  node_id?: string;
  label?: string;
  description?: string;
  intensity?: number;
}

export interface UpdateBeatInput {
  id: string;
  label?: string;
  description?: string;
  intensity?: number;
}

// Mirrors engine/internal/plot Spine / SceneBeats / Beat (plot.spine_panel RPC).
export interface PlotBeat {
  id: string;
  thread_id: string;
  thread_name: string;
  thread_color: string;
  label: string;
  description: string;
  intensity: number;
  ordinal: number;
}

export interface PlotScene {
  node_id: string;
  label: string;
  beats: PlotBeat[];
}

export interface PlotSpine {
  prev: PlotScene | null;
  current: PlotScene;
  next: PlotScene | null;
}

// Mirrors engine/internal/relationship Relationship struct.
export interface Relationship {
  id: string;
  project_id: string;
  from_id: string;
  to_id: string;
  label: string;
  notes: string;
  pair_id?: string;
  /** Where it holds in the story (#386): from since_node_id (the start when
   *  absent) until until_node_id, where the row naming it in supersedes_id
   *  takes over. Lists leave out ended rows unless include_history is set. */
  since_node_id?: string;
  until_node_id?: string;
  since_quote?: string;
  supersedes_id?: string;
}

export interface NewRelationshipInput {
  project_id: string;
  from_id: string;
  to_id: string;
  label: string;
  notes?: string;
}

export interface NewRelationshipPairInput {
  project_id: string;
  from_id: string;
  to_id: string;
  label: string;
  inverse_label: string;
  notes?: string;
}

export interface UpdateRelationshipInput {
  id: string;
  label: string;
  notes: string;
}

/** relationships.graph (#386 B2): the work at one episode. */
export interface RelationshipGraphEpisode {
  ordinal: number;
  node_id: string;
  label: string;
  title?: string;
}

export interface RelationshipGraphNode {
  entity_id: string;
  kind: EntityKind;
  name: string;
  /** Scenes it has appeared in up to the shown episode. */
  appearances: number;
  /** The episode it first appears in; absent when not yet. */
  first_episode?: number;
}

export interface RelationshipGraphStep {
  label: string;
  inverse_label?: string;
  /** Absent: from the start. */
  since_episode?: number;
  since_node_id?: string;
  quote?: string;
}

export interface RelationshipGraphEdge {
  id: string;
  from_id: string;
  to_id: string;
  label: string;
  inverse_label?: string;
  /** Took this label in the shown episode. */
  changed?: boolean;
  steps: RelationshipGraphStep[];
}

export interface RelationshipGraph {
  episodes: RelationshipGraphEpisode[];
  latest: number;
  as_of: number;
  nodes: RelationshipGraphNode[];
  edges: RelationshipGraphEdge[];
  co_appearances: Array<{ from_id: string; to_id: string; scenes: number }>;
}

/** relationships.change (#386). inverse_label is the partner's new label,
 *  its old one when left out. */
export interface ChangeRelationshipInput {
  id: string;
  at_node_id: string;
  label: string;
  inverse_label?: string;
  quote?: string;
}

// Mirrors engine/internal/note Note struct.
export interface Note {
  id: string;
  node_id: string;
  anchor: number;
  /** Empty on a highlight. */
  body: string;
  /** The passage the note is about; empty on one from before notes had it. */
  quote: string;
  /** The text just before the quote, to tell repeats of it apart. */
  prefix: string;
  /** 1-based, as the engine numbers paragraphs. */
  paragraph: number;
  /** When the writer ticked it off, 0 while it is open. */
  resolved_at: number;
  created_at: number;
}

/** Where in its scene a note belongs. */
export type NotePosition = Pick<Note, "quote" | "prefix" | "paragraph">;

export type FactStatus = "verified" | "uncertain" | "intentional_fiction" | "stale";

export interface FactSource {
  id: string;
  card_id: string;
  url: string;
  title: string;
  snippet: string;
  accessed_at: number;
}

export interface FactSourceInput {
  url: string;
  title?: string;
  snippet?: string;
  accessed_at?: number;
}

export interface FactCard {
  id: string;
  project_id: string;
  node_id?: string;
  claim: string;
  result: string;
  status: FactStatus;
  category: string;
  sources: FactSource[];
  created_at: number;
  updated_at: number;
}

export interface NewFactInput {
  project_id: string;
  node_id?: string;
  claim: string;
  result: string;
  status: FactStatus;
  category?: string;
  sources: FactSourceInput[];
}

export interface NewFactFromUrlInput {
  project_id: string;
  node_id?: string;
  claim: string;
  result?: string;
  status?: FactStatus;
  category?: string;
  url: string;
}

export interface UpdateFactInput {
  id: string;
  claim?: string;
  result?: string;
  status?: FactStatus;
  category?: string;
}

export interface NewNoteInput extends NotePosition {
  node_id: string;
  body: string;
}

export interface UpdateNoteInput {
  id: string;
  body: string;
}

// Mirrors engine/internal/ai NoteBrief (used in ai_runs.context_json).
export interface NoteBrief {
  anchor: number;
  body: string;
}

export type CompanionReferenceSource = "text" | "clipboard" | "markdown" | "file";
export type CompanionReferencePurpose = "style" | "content" | "canon" | "constraint";
export type CompanionReferenceStatus = "active" | "summarized" | "disabled";

export type ProposalOpType =
  | "create_thread" | "update_thread"
  | "add_beat" | "update_beat" | "delete_beat"
  | "set_outline"
  | "set_scene_text"
  | "remember"
  | "create_entity" | "update_entity" | "create_relationship"
  /** #386: a relationship turning into another from a scene on. */
  | "change_relationship"
  | "create_scene" | "create_outline_node"
  | "create_fact_card"
  /** A ledger item (#387): no op, its change is in SuggestionItem.ledger. */
  | "ledger_entry";

/** A proposed story ledger change. Mirrors proposals.LedgerItem: without
 *  entry_id an entry to add, with one a change to that entry. */
export interface ProposalLedgerItem {
  entry_id?: string;
  kind?: string;
  subject?: string;
  body?: string;
  status?: string;
  planted_node_id?: string;
  planted_quote?: string;
  due_node_id?: string;
  paid_node_id?: string;
  paid_quote?: string;
}

export interface ProposalOp {
  op: ProposalOpType;
  ref?: string;
  name?: string;
  color?: string;
  summary?: string;
  thread_id?: string;
  thread_ref?: string;
  node_id?: string;
  beat_id?: string;
  label?: string;
  description?: string;
  intensity?: number;
  outline?: string;
  text?: string;
  category?: string;
  kind?: string;
  role?: string;
  attributes?: Record<string, string>;
  /** create_entity sets aliases; update_entity only adds to the existing
   *  list and never removes one (story-assist Phase 3, 3.A.2). */
  aliases?: string[];
  entity_id?: string;
  from?: string;
  from_ref?: string;
  to?: string;
  to_ref?: string;
  notes?: string;
  after_node_id?: string;
  after_node_ref?: string;
  title?: string;
  node_ref?: string;
  parent_node_id?: string;
  parent_node_ref?: string;
  inverse_label?: string;
  claim?: string;
  result?: string;
  status?: FactStatus;
  sources?: FactSourceInput[];
}

export interface CompanionApplyOpsFailure {
  index: number;
  op?: string;
  error: string;
}

export interface AppliedNodeChange {
  node_id: string;
  op: string;
  content_version: number;
  char_count: number;
  text_preview?: string;
}

/** What a pending outline change would do to the tree. */
export interface OutlineChangeCounts {
  created: number;
  renamed: number;
  deleted: number;
  moved: number;
  /** Ops in the same batch that do not touch the tree (beats, world-building). */
  other: number;
}

export interface OutlinePreviewNode {
  ref?: string;
  node_id?: string;
  label?: string;
  title?: string;
  kind?: string;
  depth: number;
  action: "create" | "rename" | "delete" | "move";
}

export interface OutlineChangePreview {
  summary?: string;
  counts: OutlineChangeCounts;
  tree?: OutlinePreviewNode[];
  truncated?: number;
  ops: ProposalOp[];
}

/** Steps a long companion run walks through, shown as progress in the panel. */
export type CompanionPhase =
  | "requesting"
  | "generating"
  | "querying"
  | "searching"
  | "fetching"
  | "verifying"
  | "applying"
  | "applied";

/** One curated-memory document: the global writer profile, or one work's notes. */
export interface MemoryDocument {
  scope: "writer_profile" | "work_notes";
  project_id?: string;
  body: string;
  chars_used: number;
  chars_budget: number;
  updated_at: number;
}

/** memory.get's shape: both documents, since Settings needs both at once. */
export interface MemoryState {
  writer_profile: MemoryDocument;
  work_notes: MemoryDocument;
}

/** One line moved out of a work's notes, from memory.archive.list. */
export interface ArchivedNote {
  id: string;
  project_id: string;
  body: string;
  source_message_id?: string;
  archived_at: number;
}

/** memory-changed's payload. "agent" and "external" come from mcphost's
 *  linetta_edit_memory tool (mcphost/tools_write.go); "writer" is a save made
 *  by the person at the keyboard, from memory.set. */
export interface MemoryChangedPayload {
  scope: MemoryDocument["scope"];
  project_id?: string;
  source: "agent" | "external" | "writer";
}

/** Where a skill lives: global to the writer, or scoped to one work. */
export type SkillScope = "writer" | "work";

/** Who wrote a skill last — the writer editing by hand, or the agent that
 *  authored it during a session. */
export type SkillAuthor = "writer" | "agent";

/** One row of the Settings skill list: the whole SKILL.md except its body.
 *  skills.read fetches the body of the one the writer opens. */
export interface SkillSummary {
  name: string;
  scope: SkillScope;
  project_id?: string;
  description: string;
  author: SkillAuthor;
  enabled: boolean;
  updated_at: number;
  body_runes: number;
  body_budget: number;
}

/** One full SKILL.md, as skills.read returns it.
 *
 *  parse_error is set only when the file on disk is not a readable skill —
 *  frontmatter the writer broke by hand, which is the same file skills.list
 *  reports as a diagnostic. Then `body` is the file VERBATIM (every byte,
 *  broken frontmatter included), `description` is empty and `name` is the
 *  folder's, because the file's own could not be read. The pane must show
 *  the message: a writer handed that body with no explanation would save it
 *  straight back and wonder why the skill still does not appear. */
export interface Skill extends SkillSummary {
  body: string;
  parse_error?: string;
}

/** skills.write and skills.restore return the stored skill plus one field the
 *  document itself does not carry. versioned=false means the file changed but
 *  the version row did not land: that one edit cannot be reverted, and the
 *  writer has to be told rather than finding out when they try. */
export interface SkillWriteResult extends Skill {
  versioned: boolean;
}

/** skills.delete's shape: the same flag, and for a sharper reason — a
 *  deletion whose version row did not land took the body with it. */
export interface SkillDeleteResult {
  versioned: boolean;
}

/** Something on disk that should have been a skill and is not — a SKILL.md
 *  the writer broke by hand. It is never listed as a skill (it must not reach
 *  a prompt) and always reported here, because a broken skill has to be
 *  visible before it can be fixed. */
export interface SkillDiagnostic {
  path: string;
  message: string;
}

/** skills.list's shape: both scopes at once, plus what could not be read. */
export interface SkillsListResult {
  skills: SkillSummary[];
  diagnostics: SkillDiagnostic[];
}

/** One version of a skill, newest first out of skills.history. The body
 *  travels with each row because skills.restore takes only an id — this is
 *  the only place the writer can see what they are about to revert to. */
export interface SkillVersion {
  id: string;
  name: string;
  scope: SkillScope;
  project_id?: string;
  description: string;
  author: SkillAuthor;
  body: string;
  body_runes: number;
  reason: "created" | "edited" | "deleted";
  created_at: number;
}

/** One name skills.orphaned found in the version log with no file behind it
 *  (#119): the daily backup carries skill_snapshots but never the
 *  `<LINETTA_HOME>/skills` directory, so a skill lost from disk — by hand, or
 *  by restoring that backup — drops out of skills.list even though its
 *  history still has it. No body: the writer opens the same history panel
 *  skills.history already feeds to see versions and restore one. */
export interface OrphanedSkill {
  name: string;
  scope: SkillScope;
  project_id?: string;
  description: string;
  latest_at: number;
}

/** skills.orphaned's shape: mirrors skills.list's "writer scope always, work
 *  scope only with a project id" rule, answered from skill_snapshots instead
 *  of the filesystem. */
export interface OrphanedSkillsResult {
  skills: OrphanedSkill[];
}

/** skills-changed's payload. "agent" and "external" come from mcphost's
 *  linetta_edit_skill tool (mcphost/tools_write.go); "writer" is a save made
 *  by the person at the keyboard, from skills.write, skills.delete or
 *  skills.restore. */
export interface SkillChangedPayload {
  scope: SkillScope;
  project_id?: string;
  name: string;
  source: "agent" | "external" | "writer";
}

export interface CharacterVisualSheet {
 entity_id: string;
 age_range: string;
 build: string;
 hair: string;
 outfit: string;
 signature: string;
 palette: string;
 notes: string;
 updated_at: number;
}
export interface ReferenceImageMeta {
 id: string;
 entity_id: string;
 mime: string;
 caption: string;
 byte_size: number;
 ordinal: number;
 created_at: number;
}
/** One work's checkable style rules (#162). */
export interface StyleRules {
  project_id: string;
  avoid_phrases: string[];
  /** In characters; 0 means no limit. */
  max_sentence_chars: number;
  /** True: max_sentence_chars is the work's own (0 = no limit). False: the
   *  work follows the writer's limit (#179). */
  own_sentence_limit?: boolean;
  /** "This work does not follow the writer's default style." */
  ignore_writer_style?: boolean;
  /** The scene the writer set as the prose to match, or "". */
  anchor_node_id: string;
  /** The anchor's content_version when the writer set it; the engine fills it,
   *  never the client. Not the work-direction focus's anchor. */
  anchor_version?: number;
  updated_at: number;
  /** Only on the rules a check ran against: the phrases from the writer's
   *  default style, and where the sentence limit came from. */
  writer_phrases?: string[];
  sentence_limit_source?: StyleRuleSource;
}
/** Whose rule: the writer's default style, or this work's own. */
export type StyleRuleSource = "writer" | "work";
/** The writer's default checkable rules, under every work's own (#179). */
export interface WriterStyleRules {
  avoid_phrases: string[];
  /** In characters; 0 means no limit. */
  max_sentence_chars: number;
  updated_at: number;
}
/** style.get_writer_rules: the writer's default rules with their prose notes (#182). */
export interface WriterStyleState extends WriterStyleRules {
  notes: string;
  /** The most the notes may be, in characters. */
  notes_limit: number;
}
/** style.get_rules: the work's own rules, the writer's, and what a check runs against. */
export interface StyleRulesState extends StyleRules {
  writer: WriterStyleRules;
  effective: StyleRules;
  /** The writer's default style notes, which this work's brief carries unless it opts out. */
  writer_notes?: string;
}
export type LedgerKind = "promise" | "gag" | "question" | "decision" | "number" | "timeline" | "knowledge" | "cut_plan";

/** ledger.timeline (#386 A). Mirrors ledger.Timeline (timeline.go): episode
 *  ordinals are 1-based and computed by the engine. */
export interface LedgerTimelinePoint {
  episode: number;
  node_id: string;
  quote?: string;
}

export interface LedgerTimelineEntry {
  id: string;
  kind: string;
  subject?: string;
  body: string;
  status: string;
  planted?: LedgerTimelinePoint;
  due?: LedgerTimelinePoint;
  paid?: LedgerTimelinePoint;
  overdue?: boolean;
  open_for?: number;
}

export interface LedgerTimeline {
  episodes: { ordinal: number; node_id: string; label: string; title?: string }[];
  parts: { node_id: string; label: string; title?: string; from: number; to: number }[];
  /** The last episode with any prose; 0 when none. */
  latest: number;
  /** The open scene's episode; 0 or absent when unknown. */
  current?: number;
  entries: LedgerTimelineEntry[];
}
export type LedgerStatus = "open" | "paid" | "dropped";
export interface LedgerEntry {
  id: string;
  project_id: string;
  kind: LedgerKind;
  subject: string;
  body: string;
  status: LedgerStatus;
  planted_node_id?: string;
  planted_quote?: string;
  due_node_id?: string;
  paid_node_id?: string;
  paid_quote?: string;
  source: "writer" | "agent" | "external";
  /** Held fixed by the writer: reaches every brief and no agent can change it. */
  pinned?: boolean;
  /** What about the subject a fact fixes. A fact holds from planted_node_id. */
  attribute?: string;
  valid_to_node_id?: string;
  superseded_by?: string;
  strength?: "hard" | "soft";
  value_num?: number;
  /** How far a promise runs; the brief drops one past its reach unless it is due. */
  reach?: "arc" | "volume" | "work";
  /** A question's truth, which only the writer knows until the story tells it. */
  answer?: string;
  /** The question a knows fact (attribute 앎) is about; value_num 1 knows, 0 does not. */
  about?: string;
  created_at: number;
  updated_at: number;
}
/** A scene the "who knows what" table can be read at, in story order. */
export interface KnowsScene {
  node_id: string;
  label: string;
  parent_label?: string;
  flashback?: boolean;
}
/** A question still open at the scene with an answer written down. The answer
 *  itself is not sent: the table is about who knows it. */
export interface KnowsSecret {
  id: string;
  subject?: string;
  body: string;
  /** Where the reader learns it, when that comes later in the story. */
  paid_node_id?: string;
}
/** One character the scene mentions; cells are keyed by question id and a
 *  missing cell means nothing is recorded. */
export interface KnowsRow {
  subject: string;
  entity_id: string;
  cells: Record<string, { knows: boolean; node_id?: string }>;
}
export interface KnowsAt {
  scenes: KnowsScene[];
  /** Empty when no scene on the story was asked for. */
  node_id: string;
  secrets: KnowsSecret[];
  rows: KnowsRow[];
}
/** One elapsed count (or one age in years) and what the comparison says of it. */
export interface TimeFact {
  entry: LedgerEntry;
  conflicts: { entry_id: string; body: string; reason: string }[];
  /** The count before it in story order. jump_days comes only when neither
   *  scene's story date is known: the engine reports the jump, not a conflict. */
  previous?: { entry_id: string; value_num: number; delta: number; jump_days?: number; scenes_between?: number };
}
/** One event's counts, or one person's age (no event). */
export interface TimeRow {
  event?: LedgerEntry;
  subject: string;
  facts: TimeFact[];
}
/** ledger.story_time: a work's elapsed times laid out by scene (longform Phase 8). */
export interface StoryTime {
  scenes: KnowsScene[];
  /** Scene id → story date in days, where the scene's own facts give one. */
  clocks: Record<string, number>;
  events: TimeRow[];
  ages: TimeRow[];
  /** Scene ids in the order they happen, which a flashback makes differ from
   *  the order they are read in. */
  order: string[];
  /** Flashbacks nothing dates, so they are not in order. */
  undated: string[];
  /** Scene id → the time of day and main event its story date entry gives. */
  moments: Record<string, string>;
}
export interface PartArc {
  node_id: string;
  label: string;
  role: string;
  goal: string;
  /** 0 is unset; otherwise 1 to 10. */
  tension: number;
}
/** One scene waiting for a settlement pass (longform Phase 6). */
export interface PendingSettlementItem {
  node_id: string;
  label: string;
  /** The parent node's label, when the scene has one: 3화 for 씬 1. */
  parent_label?: string;
}
export interface PendingSettlement {
  /** Whether the writer has settlement switched on. Nothing waits while it is off. */
  enabled: boolean;
  /** In story order. */
  items: PendingSettlementItem[];
}
export interface LedgerState {
  entries: LedgerEntry[];
  parts: PartArc[];
  /** Scene and part labels, by node id. */
  labels: Record<string, string>;
}
export interface StyleViolation {
  node_id: string;
  label: string;
  rule: "avoid_phrase" | "sentence_too_long" | "parallel_contrast" | "narrator_explains" | "repeated_line" | "ending_formula";
  /** 1-based, counting the scene's non-empty paragraphs. */
  paragraph: number;
  phrase?: string;
  excerpt: string;
  length?: number;
  limit?: number;
  /** For avoid_phrase and sentence_too_long: whose rule it broke. */
  source?: StyleRuleSource;
}
/** How the dialogue paragraphs of a manuscript are paced (engine style.Rhythm). */
export interface StyleRhythm {
  dialogue_paragraphs: number;
  dialogue_median: number | null;
  body_chars: number;
  dialogue_per_1000: number;
  long_runs: number;
}
export type StyleCompareReason =
  | "no_anchor" | "anchor_deleted" | "anchor_other_work" | "same_scene" | "small_sample";
/** style.compare: this scene's dialogue pacing beside the style anchor's. */
export interface StyleAnchorComparison {
  anchor: {
    node_id: string;
    label: string;
    title: string;
    content_version: number;
    set_version: number;
    /** Edited after the writer set it. */
    changed: boolean;
  } | null;
  comparison: {
    status: "ok" | "review" | "unavailable";
    reason?: StyleCompareReason;
    median_ratio: number | null;
    density_ratio: number | null;
    anchor: StyleRhythm;
    target: StyleRhythm;
  };
}
/** style.check: the rules the check ran against, and what it found. */
export interface StyleCheckResult {
  rules: StyleRules;
  scenes_checked: number;
  /** Every violation found; `violations` may hold fewer when `truncated`. */
  total: number;
  violations: StyleViolation[];
  truncated: boolean;
}
/** style.get_draft: a style profile an agent proposed, waiting for the writer (#163). */
export interface StyleDraftState {
  pending: boolean;
  draft: { project_id: string; body: string; author: string; created_at: number };
  /** The size an approved profile may be, in characters. */
  limit: number;
}
/** One before/after example of a fix, and where it stands with the writer. */
export type StyleCorrectionStatus = "proposed" | "approved" | "rejected" | "withdrawn";
export interface StyleCorrection {
  id: string;
  project_id: string;
  /** The scene it came from; informational, the scene may be gone. */
  node_id: string;
  source_version: number;
  before: string;
  after: string;
  reason: string;
  scene_type: string;
  status: StyleCorrectionStatus;
  author: "agent" | "writer";
  created_at: number;
  decided_at: number;
}
export interface StyleCorrectionInput {
  project_id: string;
  before: string;
  after: string;
  reason: string;
  scene_type: string;
  node_id?: string;
}
/** Whether an approved draft replaces the style notes or is added after them. */
export type StyleApproveMode = "replace" | "append";

/**
 * The writer's current focus for a work (story-assist Phase 1), and what
 * direction.get_focus can tell about it right now. Present is false when no
 * focus is set — a valid state, not an error.
 */
export interface FocusState {
  project_id: string;
  body: string;
  anchor_node_id?: string;
  set_at: number;
  present: boolean;
  /** -1 when the anchor episode was recorded but no longer exists. */
  episodes_since: number;
  stale: boolean;
}

/** One scene's intent (story-assist Phase 1): its goal, and what to keep or avoid. */
export interface SceneIntent {
  node_id: string;
  project_id: string;
  goal: string;
  keep: string[];
  avoid: string[];
  updated_at: number;
}

/** direction.get_scene_intent's reply. */
export interface SceneIntentState {
  present: boolean;
  intent: SceneIntent;
}

/** story-assist Phase 2: categories, kinds, severities and statuses an observation carries. */
export type ContinuityCategory =
  | "character"
  | "place"
  | "item"
  | "relationship"
  | "timeline"
  | "fact"
  | "plot"
  | "direction"
  | "other";
export type ContinuityKind = "contradiction" | "gap" | "question";
export type ContinuitySeverity = "high" | "medium" | "low";
export type ContinuityStatus = "open" | "dismissed" | "resolved" | "replaced";
export type ContinuityRefType = "entity" | "fact" | "beat" | "scene";

/** One ref an observation cites, with the display name continuity.list resolved. */
export interface ContinuityRef {
  type: ContinuityRefType;
  id: string;
  paragraph?: number;
  quote?: string;
  /** Empty when the ref no longer resolves (its target was deleted since). */
  label?: string;
}

/** A passage to open: a scene and a paragraph range in it, numbered as the
 *  engine numbers them (style.Paragraphs), with the quote to light. */
export interface PassageTarget {
  nodeId: string;
  paragraphFrom: number;
  /** Defaults to paragraphFrom. */
  paragraphTo?: number;
  quote?: string;
  /** A note's own passage, which the editor knows even where its words repeat. */
  noteId?: string;
}

/** One stored continuity observation. */
export interface ContinuityObservation {
  id: string;
  check_id: string;
  project_id: string;
  node_id: string;
  category: ContinuityCategory;
  kind: ContinuityKind;
  severity: ContinuitySeverity;
  summary: string;
  suggestion: string;
  paragraph_from: number;
  paragraph_to: number;
  quote: string;
  refs: ContinuityRef[];
  status: ContinuityStatus;
  status_at: number;
  created_at: number;
}

/** One continuity check (a scene's reading) plus its observations, from continuity.list. */
export interface ContinuityCheck {
  id: string;
  project_id: string;
  node_id: string;
  /** The checked scene's outline path, e.g. "1부 / 1장 / 씬 3". */
  breadcrumb: string;
  content_version: number;
  source: "agent" | "external";
  note: string;
  checked_at: number;
  /** True once the scene's current content_version no longer matches this check's. */
  stale: boolean;
  observations: ContinuityObservation[];
}

/** continuity.open_counts's reply: node_id -> open observation count. */
export interface ContinuityOpenCounts {
  counts: Record<string, number>;
}

/** continuity-changed's payload: an observation's status changed from Story
 *  World (continuity.set_status). ContextPanel's open-observation badge
 *  listens for this rather than relying on an unrelated remount to notice. */
export interface ContinuityChangedPayload {
  project_id: string;
  node_id?: string;
}

// ---------- Suggestions inbox (story-assist Phase 3) ----------
//
// An agent's linetta_propose_story_ops candidates, and the writer's
// item-by-item accept/reject of them. Op reuses ProposalOp (the same
// storyops.Op mirror linetta_apply_story_ops' own pending-approval preview
// uses) rather than a second copy of the same 30-odd fields.

export type SuggestionPurpose = "general" | "import_extraction" | "forecast" | "organize" | "world_edit";
export type SuggestionSource = "agent" | "external";
/** "reverting" means proposals.Undo has committed to revert this item but
 *  has not yet confirmed the outcome — the engine's own StatusReverting.
 *  ProposalInbox shows it as "되돌리는 중 · 확인 필요" and disables its
 *  accept checkbox; proposals.accept refuses it outright either way. */
export type SuggestionItemStatus = "pending" | "accepted" | "rejected" | "failed" | "reverting";

/** One quote an agent cited, with the scene's breadcrumb proposals.list resolved. */
export interface SuggestionEvidence {
  node_id: string;
  paragraph: number;
  quote: string;
  breadcrumb?: string;
}

/** A possible match against an existing entity (entity_id set) or another
 *  pending item's create_entity (item_id set) — informational only; the
 *  engine never merges on its own. */
export interface SuggestionDuplicate {
  entity_id?: string;
  item_id?: string;
  name: string;
  kind: string;
  /** partial: likely the same, written short — "민준" for "강민준" (#387). */
  matched: "exact" | "exact_kind_mismatch" | "partial";
}

/** A name the writer turned down; a tidy-up may not propose it again (#387). */
export interface DismissedName {
  kind: string;
  name: string;
  dismissed_at: number;
}

export interface SuggestionItemResult {
  created_id?: string;
  /** created_id was already in the work: the item's name and kind matched it. */
  linked_existing?: boolean;
  error?: string;
  /** Set on a failure the inbox words itself. */
  code?: "dependency_missing" | "name_taken" | "field_changed";
  /** What an accepted field change wrote: it can be put back while this is set. */
  applied?: string;
}

/** One field of an element, as proposals.list sends it with a change to it. */
export interface EntityFieldValue {
  field: "role" | "summary" | "attribute";
  /** The attribute's name. */
  key?: string;
  value: string;
  /** False when the element had no such attribute. */
  exists: boolean;
}

/** What Story World's AI button can be asked for. */
export type WorldAction = "fill" | "shorten" | "similar" | "ask";

/** agent.world_edit's reply: a run, or why there is none to make. */
export interface WorldEditStart {
  started: boolean;
  run_id?: string;
  nothing?: "not_in_manuscript" | "no_long_summary" | "no_elements";
}

/** Two elements that may be one. */
export interface SimilarPair {
  a: string;
  a_name: string;
  b: string;
  b_name: string;
  reason: string;
}

/** agent.world, once a run of the AI button is over. */
export interface WorldEditDonePayload {
  project_id: string;
  entity_id?: string;
  run_id: string;
  action: WorldAction;
  outcome: "done" | "cancelled" | "timeout" | "failed";
  /** Why the provider refused a run that failed. */
  reason?: string;
  item_ids: string[];
  note?: string;
  similar?: SimilarPair[];
  /** Elements this run did not get to. */
  omitted?: number;
}

/** One stored proposal item, from proposals.list. */
export interface SuggestionItem {
  id: string;
  proposal_id: string;
  ordinal: number;
  op_type: ProposalOpType;
  op: ProposalOp;
  /** Set on a ledger item (op_type "ledger_entry"). */
  ledger?: ProposalLedgerItem;
  /** Set on a change to one field of one element: what the field held. */
  before?: EntityFieldValue;
  target_name?: string;
  target_kind?: EntityKind;
  /** Human-readable headline, e.g. "새 인물: 하린 — 검술 사범". */
  summary: string;
  depends_on: string[];
  /** True when a dependency's item was rejected — "의존 항목이 거절됨". */
  blocked_by_rejected: boolean;
  evidence: SuggestionEvidence[];
  from_node_ids: string[];
  duplicates: SuggestionDuplicate[];
  status: SuggestionItemStatus;
  result: SuggestionItemResult;
  status_at: number;
  /** Set once this item is accepted as part of a purpose=forecast
   *  structural batch (or an add_beat that depended on one) — pass it to
   *  proposals.undo to revert the whole batch together. */
  undo_batch_id?: string;
}

/** One submitted batch plus its items, from proposals.list. */
export interface SuggestionBatch {
  id: string;
  project_id: string;
  purpose: SuggestionPurpose;
  /** Set when purpose is "forecast": the forecast this batch reflects
   *  into the outline. */
  forecast_id?: string;
  source: SuggestionSource;
  summary: string;
  created_at: number;
  items: SuggestionItem[];
}

/** proposals.accept's reply: each requested item's outcome. */
export interface AcceptSuggestionsResult {
  items: SuggestionItem[];
  /** Every storyops undo batch this call created — usually at most one.
   *  Show a "되돌리기" button keyed to the first entry when non-empty. */
  undo_batch_ids?: string[];
}

/** proposals.extraction_progress's reply: how far a purpose=import_extraction
 *  sweep has gotten, and which episode to continue from. */
export interface ExtractionProgress {
  total_episodes: number;
  covered_episodes: number;
  next_episode?: {
    node_id: string;
    label: string;
    title: string;
    ordinal: number;
    whole?: boolean;
  };
  pending_items: number;
}

/** proposals.extraction_estimate's reply: the whole manuscript's size and a
 *  rough input-token budget, shown before a sweep starts. An estimate, not
 *  a billed cost. */
export interface ExtractionEstimate {
  episodes: number;
  chars: number;
  input_tokens: number;
}

/** proposals-changed's payload: the inbox itself changed — an agent
 *  submitted a batch, or the writer accepted/rejected an item. Separate
 *  from mcp-changed, which means an MCP client wrote the manuscript. */
export interface ProposalsChangedPayload {
  project_id: string;
  kinds: string[];
}

// ---------------------------------------------------------------------------
// Forecasts (story-assist Phase 4): possible continuations an agent drafted
// for the writer to compare. Never canon — see forecast.list's own doc
// comment. Named Forecast* throughout, distinct from the Suggestion* names
// the inbox uses (Phase 3's own convention).

export type ForecastSource = "agent" | "external";
export type ForecastRiskKind = "continuity" | "causality" | "character" | "direction" | "pacing" | "other";

export interface ForecastBranchBeat {
  episode_offset: number;
  summary: string;
}

/** One character's choice at the branch point, with the entity's current
 *  name resolved by forecast.list — empty if the entity was since deleted. */
export interface ForecastDecision {
  entity_id: string;
  decision: string;
  entity_name?: string;
}

export interface ForecastProjectedChanges {
  characters?: string[];
  relationships?: string[];
  world?: string[];
  threads?: string[];
}

/** One way a branch could go wrong, with whichever ref it names resolved
 *  to display text by forecast.list. */
export interface ForecastRisk {
  kind: ForecastRiskKind;
  description: string;
  entity_id?: string;
  fact_id?: string;
  node_id?: string;
  entity_name?: string;
  fact_claim?: string;
  node_breadcrumb?: string;
}

/** One stored continuation. */
export interface ForecastBranch {
  id: string;
  title: string;
  premise: string;
  beats: ForecastBranchBeat[];
  decisions?: ForecastDecision[];
  changes?: ForecastProjectedChanges;
  risks?: ForecastRisk[];
  unknowns?: string[];
  direction_fit?: string;
}

/** What changed since a forecast's input fingerprint was taken —
 *  "characters" with count 2, or "episodes" with the changed episodes'
 *  own labels. */
export interface ForecastStaleReason {
  group: string;
  count?: number;
  episode_labels?: string[];
}

/** One row of forecast.list: a saved comparison plus its staleness,
 *  recomputed fresh on every call — never a cached flag. */
export interface Forecast {
  id: string;
  project_id: string;
  divergence: string;
  base_node_id?: string;
  horizon: number;
  branches: ForecastBranch[];
  source: ForecastSource;
  selected_branch?: string;
  selected_at?: number;
  created_at: number;
  stale: boolean;
  reasons?: ForecastStaleReason[];
  /** The episode these branches were drawn from, e.g. "3화". */
  base_episode_label?: string;
}

/** forecast.select's reply: confirmation plus the staleness warning — a
 *  stale forecast may still be selected (the engine does not refuse it). */
export interface SelectForecastResult {
  ok: boolean;
  stale: boolean;
  reasons?: ForecastStaleReason[];
}
export interface ArtStyle {
 project_id: string;
 style: string;
 negative_prompt: string;
 updated_at: number;
}

/** The private vault's view of one work (engine/internal/vault). */
export type VaultWorkState = "not_uploaded" | "synced" | "local_changes" | "remote_changes" | "conflict";

export type VaultAccountMode = "full" | "terms_outdated" | "read_only" | "none";

export interface VaultAccount {
  mode: VaultAccountMode;
  status: string;
  retrieve_until: string;
  terms_accepted: boolean;
  usage: { bytes: number; quota_bytes: number };
  limits: { blob_bytes: number; restore_points: number; items: number; blobs_per_revision: number };
}

/** Title and project_id stay empty until this device holds a key that opens the item. */
export interface VaultItemView {
  item_id: string;
  project_id: string;
  title: string;
  head_revision: number;
  base_revision: number;
  updated: string;
  bytes: number;
  on_this_device: boolean;
  /** Another device deleted the work; only its restore points are left. */
  deleted?: boolean;
}

export interface VaultOverview {
  connected: boolean;
  key_stored: boolean;
  key_mismatch: boolean;
  account: VaultAccount | null;
  items: VaultItemView[];
  /** Something the last library sync left the writer to know about. */
  library_warning?: "profile_refused" | "style_refused";
}

export interface SyncWork {
  project_id: string;
  item_id?: string;
  title: string;
  state: VaultWorkState | "deleted" | "removed";
  /** A reason code when this one work could not be moved. */
  problem?: string;
}

export interface SyncStatus {
  enabled: boolean;
  state: "off" | "idle" | "running" | "waiting" | "stopped";
  /** A reason code when stopped or waiting. */
  reason?: string;
  last_success_at: number;
  works: SyncWork[];
  /** Works moved to the archive because another device deleted them. */
  archived: string[];
}

/** One place the library can be kept. */
export interface SyncTargetView {
  id: string;
  configured: boolean;
  /** False where this build can only write to it: a folder under MAS. */
  can_primary: boolean;
  bytes: number;
  last_success_at: number;
  reason?: string;
}

export interface SyncTargets {
  primary: string;
  mirrors: string[];
  key_stored: boolean;
  targets: SyncTargetView[];
}

export interface SyncPreview {
  works: number;
  bytes: number;
}

/** One line of what travels. The required line has an empty id. */
export interface VaultItemCategory {
  id: string;
  bytes: number;
  enabled: boolean;
  required: boolean;
}

export interface VaultItems {
  categories: VaultItemCategory[];
}

export interface VaultRestorePoint {
  revision: number;
  created: string;
  bytes: number;
}

export interface VaultWorkStatus {
  project_id: string;
  state: VaultWorkState;
  item_id?: string;
  base_revision: number;
  head_revision: number;
  last_synced_at: number;
  restore_points: VaultRestorePoint[];
}

/** recovery_key is present only on the call that created it, which has not stored it. */
export interface VaultSetupResult {
  key_stored: boolean;
  recovery_key?: string;
}

export interface VaultPushResult {
  item_id: string;
  head_revision: number;
  unchanged: boolean;
}

export interface VaultPullResult {
  project_id: string;
  item_id: string;
  revision: number;
  head_revision: number;
  snapshot_path?: string;
  copy_project_id?: string;
  files_restored: boolean;
}

/** One step of a push or a pull, in blobs (the vault-progress event). */
export interface VaultProgress {
  project_id: string;
  item_id: string;
  phase: "upload" | "download" | "apply";
  done: number;
  total: number;
}

export interface VaultResolveResult {
  push?: VaultPushResult;
  pull?: VaultPullResult;
}

/** One work readers can see on Linetta Works (works.gallery). */
export interface WorksGalleryWork {
  id: string;
  slug: string;
  title: string;
  blurb: string;
  genres: string[];
  /** The site's genre key, e.g. "fantasy"; "" before it is classified. */
  category: string;
  serial_status: "ongoing" | "completed" | string;
  author: { handle: string; pen_name: string };
  episode_count: number;
  latest_number: number;
  latest_at: string;
  /** The cover's hash; "" when the work shows no cover. */
  cover: string;
  /** The work's page on the site. */
  url: string;
}

export interface WorksGalleryPage {
  q: string;
  genre: string;
  page: number;
  total_pages: number;
  total: number;
  items: WorksGalleryWork[];
  /** The site's address. */
  site: string;
}

/** One episode outside the work's episode bounds. */
export interface SubmissionEpisode {
  node_id: string;
  /** The episode's first scene, where the app opens it. */
  scene_id: string;
  label: string;
  chars: number;
  /** Negative under the minimum, positive over the maximum. */
  delta: number;
}

/** The work measured against its submission rule (projects.submission_check). */
export interface SubmissionReport {
  has_rule: boolean;
  /** False for a work without episodes (a short story). */
  structured: boolean;
  episodes: number;
  min_episodes: number;
  /** Whether the work bounds episode length; without it meeting/short/long say nothing. */
  episode_rule: boolean;
  meeting: number;
  short: SubmissionEpisode[];
  long: SubmissionEpisode[];
  total_chars: number;
  total_min: number;
  total_max: number;
  total_state: "short" | "ok" | "long" | "progress";
  total_delta?: number;
  needs_synopsis: boolean;
  has_synopsis: boolean;
  ready: boolean;
}

/** A work's rough length in 200-character manuscript sheets (projects.manuscript_pages). */
export interface ManuscriptPages {
  lines: number;
  pages: number;
}

/** agent.organize (#387): what was asked of the pass. Not started when every
 *  long enough scene of the episode was already read as it is. */
export interface OrganizeResult {
  started: boolean;
  episode_label: string;
  scenes: number;
  unchanged: number;
  short: number;
  /** On its own: scenes changed by too little to read again. */
  small?: number;
  /** On its own: organizing is off, or set to another moment. */
  off?: boolean;
}

/** search.semantic_status (#384). */
export interface SemanticModelStatus {
  installed: boolean;
  downloading: boolean;
  received: number;
  total: number;
  error?: string;
}

export interface SemanticStatus {
  /** False on a build that cannot run the model. */
  supported: boolean;
  enabled: boolean;
  model: SemanticModelStatus;
  /** How far the asked-about work's paragraphs are embedded. */
  index?: { project_id: string; done: number; total: number };
}
