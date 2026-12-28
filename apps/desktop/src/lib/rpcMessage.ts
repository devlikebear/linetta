import { useI18n } from "./i18n";
import type { MessageKey } from "./i18n";
import { RPC_CODE_CONTENT_CONFLICT } from "./rpc";

type Translate = ReturnType<typeof useI18n>["t"];

/**
 * Reason codes the engine attaches to failures a reader has to understand.
 *
 * The engine sends a stable code and an English sentence; translation happens
 * here, where the ko/en/ja catalogue already lives. Anything without a code
 * falls back to the engine's own message, so an untranslated failure is still
 * visible rather than swallowed.
 *
 * Keep in step with engine/internal/rpc/reason.go.
 */
const REASON_MESSAGE_KEYS: Record<string, MessageKey> = {
  mcp_port_in_use: "errors.mcpPortInUse",
  mcp_consent_required: "errors.mcpConsentRequired",
  // The "not found" family: a record the writer asked for is gone, usually
  // because another window or a connected agent removed it.
  node_not_found: "errors.nodeNotFound",
  project_not_found: "errors.projectNotFound",
  image_not_found: "visual.notFound",
  image_too_large: "visual.tooLarge",
  unsupported_image_type: "visual.unsupported",
  too_many_images: "visual.tooMany",
  // Style rules the engine refuses rather than trims (#162).
  style_too_many_phrases: "style.tooManyPhrases",
  style_phrase_too_long: "style.phraseTooLong",
  style_sentence_limit: "style.sentenceLimit",
  style_anchor_invalid: "style.anchorInvalid",
  // Approving a proposed style profile (#163).
  style_no_draft: "style.noDraft",
  style_correction_not_found: "style.correctionNotFound",
  style_correction_transition: "style.correctionTransition",
  style_profile_empty: "style.profileEmpty",
  style_notes_too_long: "style.notesTooLong",
  style_writer_notes_too_long: "settings.writerStyle.notesTooLong",
  // The writer's own direction (story-assist Phase 1): refused rather than
  // trimmed, the same reason the style codes above are.
  direction_focus_too_long: "direction.limit.focus",
  direction_goal_too_long: "direction.limit.goal",
  direction_too_many_items: "direction.limit.items",
  direction_item_too_long: "direction.limit.item",
  direction_not_scene: "direction.notScene",
  entity_not_found: "errors.entityNotFound",
  entity_name_taken: "errors.entityNameTaken",
  entity_name_required: "errors.entityNameRequired",
  thread_not_found: "errors.threadNotFound",
  beat_not_found: "errors.beatNotFound",
  relationship_not_found: "errors.relationshipNotFound",
  relationship_change_before_start: "errors.relationshipChangeBeforeStart",
  relationship_already_changed: "errors.relationshipAlreadyChanged",
  note_not_found: "errors.noteNotFound",
  fact_card_not_found: "errors.factCardNotFound",
  // The built-in agent's provider layer (#90/#91). These must stay mapped:
  // the engine's English message for everything past consent carries the
  // provider's own response body, and the fallback below would print it
  // verbatim.
  provider_not_configured: "errors.providerNotConfigured",
  provider_consent_required: "errors.providerConsentRequired",
  provider_auth_failed: "errors.providerAuthFailed",
  provider_rate_limited: "errors.providerRateLimited",
  provider_unreachable: "errors.providerUnreachable",
  provider_timeout: "errors.providerTimeout",
  provider_rejected: "errors.providerRejected",
  provider_unavailable: "errors.providerUnavailable",
  provider_model_unsupported: "errors.providerModelUnsupported",
  provider_cli_outdated: "errors.providerCliOutdated",
  provider_cli_update_failed: "errors.providerCliUpdateFailed",
  provider_no_google_models: "errors.providerNoGoogleModels",
  provider_trial_exhausted: "errors.providerTrialExhausted",
  provider_trial_paused: "errors.providerTrialPaused",
  // Illustration drawing: what only drawing has. The provider failures above
  // apply to it too.
  image_generation_off: "errors.imageGenerationOff",
  image_consent_required: "errors.imageConsentRequired",
  image_model_required: "errors.imageModelRequired",
  image_refused: "errors.imageRefused",
  image_billing_required: "errors.imageBillingRequired",
  illustration_not_found: "errors.illustrationNotFound",
  illustration_too_large: "errors.illustrationTooLarge",
  too_many_illustrations: "errors.tooManyIllustrations",
  illustration_bad_content: "errors.illustrationBadContent",
  illustration_in_use: "errors.illustrationInUse",
  illustration_is_cover: "errors.illustrationIsCover",
  illustration_is_representative: "errors.illustrationIsRepresentative",
  // Pictures an agent asked for (illustration Phase 4).
  illustration_request_not_found: "errors.illustrationRequestNotFound",
  illustration_request_decided: "errors.illustrationRequestDecided",
  too_many_illustration_requests: "errors.tooManyIllustrationRequests",
  // The Codex login (#92). Its message names the two ports, since the fix is
  // closing whatever holds them. A failed login is not an RPC error at all —
  // codex.login_status reports it via CodexStatus.login_failed instead — so
  // this is the only Codex reason code.
  codex_port_in_use: "errors.codexPortInUse",
  // The built-in agent's loop (#93). Busy is a state the writer resolves by
  // waiting or pressing stop; the iteration limit means the turn used up its
  // budget of tool calls (or the same tool kept failing) and was cut off
  // partway, with the reply saying how far it got.
  agent_busy: "errors.agentBusy",
  organize_trial: "errors.organizeTrial",
  organize_unavailable: "errors.organizeUnavailable",
  organize_not_in_episode: "errors.organizeNotInEpisode",
  world_edit_trial: "worldAi.blocked.trial",
  world_edit_unavailable: "worldAi.blocked.off",
  agent_iteration_limit: "errors.agentIterationLimit",
  // A panic inside the turn goroutine (#93 fix round 1). The engine's English
  // Message carries the raw Go panic value for logs — this mapping is what
  // keeps that value off the screen.
  agent_internal_error: "errors.agentInternalError",
  // A turn that stopped without the model finishing: cut off at the provider's
  // output ceiling, or a last response with nothing in it. Both used to end as
  // agent.done and draw nothing at all.
  agent_output_truncated: "errors.agentOutputTruncated",
  agent_empty_reply: "errors.agentEmptyReply",
  // Images attached to a panel message: too many, too large, not a picture,
  // or a provider (the Claude Code CLI) that takes text only.
  agent_attachment_invalid: "errors.agentAttachmentInvalid",
  agent_attachment_unsupported: "errors.agentAttachmentUnsupported",
  // The built-in agent's undo (#93 fix round 1). storyops keeps only the last
  // few batches in memory, so this is the ordinary result of a restart or a
  // few more turns — not a mistake the writer made.
  agent_undo_unavailable: "errors.agentUndoUnavailable",
  // story-assist Phase 4: forecast.select naming a forecast id that is
  // gone (deleted in another window), and proposals.undo asking to
  // revert a structural batch that has aged out of storyops' in-memory
  // undo window — no snapshot fallback for either, unlike
  // agent_undo_unavailable above.
  forecast_not_found: "errors.forecastNotFound",
  proposals_undo_unavailable: "errors.proposalsUndoUnavailable",
  // Linetta Works publishing (Phase 3). Most are the site's own error codes
  // carried through; its Korean message stays in the engine's English one
  // and must not reach an English or Japanese reader.
  publish_not_connected: "errors.publishNotConnected",
  publish_consent_required: "errors.publishConsentRequired",
  publish_unauthorized: "errors.publishUnauthorized",
  publish_not_enabled: "errors.publishNotEnabled",
  publish_quota_exceeded: "errors.publishQuotaExceeded",
  publish_too_large: "errors.publishTooLarge",
  publish_invalid_slug: "errors.publishInvalidSlug",
  publish_slug_taken: "errors.publishSlugTaken",
  publish_work_not_registered: "errors.publishWorkNotRegistered",
  publish_episode_not_found: "errors.publishEpisodeNotFound",
  publish_rate_limited: "errors.publishRateLimited",
  publish_unreachable: "errors.publishUnreachable",
  publish_timeout: "errors.publishTimeout",
  publish_unavailable: "errors.publishUnavailable",
  publish_rejected: "errors.publishRejected",
  publish_not_episode: "errors.publishNotEpisode",
  publish_empty_episode: "errors.publishEmptyEpisode",
  publish_blurb_required: "errors.publishBlurbRequired",
  publish_image_too_large: "errors.publishImageTooLarge",
  publish_too_many_images: "errors.publishTooManyImages",
  publish_too_many_sheets: "errors.publishTooManySheets",
  publish_approval_gone: "errors.publishApprovalGone",
  publish_hidden_by_operator: "errors.publishHiddenByOperator",
  publish_not_supported: "errors.publishNotSupported",
  summarizer_off: "errors.summarizerOff",
  synopsis_nothing_to_summarize: "errors.synopsisNothingToSummarize",
  // The private vault (Phase 11). As above: the site's message is Korean.
  vault_not_connected: "errors.vaultNotConnected",
  vault_consent_required: "errors.vaultConsentRequired",
  vault_no_key: "errors.vaultNoKey",
  vault_bad_key: "errors.vaultBadKey",
  vault_wrong_key: "errors.vaultWrongKey",
  vault_key_exists: "errors.vaultKeyExists",
  vault_key_required: "errors.vaultKeyRequired",
  vault_key_unavailable: "errors.vaultKeyUnavailable",
  vault_unauthorized: "errors.vaultUnauthorized",
  vault_not_enabled: "errors.vaultNotEnabled",
  vault_terms_outdated: "errors.vaultTermsOutdated",
  vault_quota_exceeded: "errors.vaultQuotaExceeded",
  vault_too_large: "errors.vaultTooLarge",
  vault_conflict: "errors.vaultConflict",
  vault_local_changes: "errors.vaultLocalChanges",
  vault_damaged: "errors.vaultDamaged",
  vault_newer_version: "errors.vaultNewerVersion",
  vault_work_not_found: "errors.vaultWorkNotFound",
  vault_item_not_found: "errors.vaultItemNotFound",
  vault_revision_gone: "errors.vaultRevisionGone",
  vault_in_progress: "errors.vaultInProgress",
  vault_rate_limited: "errors.vaultRateLimited",
  vault_unreachable: "errors.vaultUnreachable",
  vault_timeout: "errors.vaultTimeout",
  vault_unavailable: "errors.vaultUnavailable",
  vault_rejected: "errors.vaultRejected",
  vault_pending: "errors.vaultPending",
  sync_target_missing: "errors.syncTargetMissing",
  sync_target_failed: "errors.syncTargetFailed",
};

// Matched on shape rather than `instanceof RpcError`: tests mock ../lib/rpc
// wholesale, which leaves the class undefined and would throw here.
export function reasonOf(error: unknown): string | null {
  if (!error || typeof error !== "object") return null;
  const data = (error as { data?: unknown }).data;
  if (!data || typeof data !== "object") return null;
  const reason = (data as { reason?: unknown }).reason;
  return typeof reason === "string" ? reason : null;
}

/** Human-readable text for a bare reason code — a failure that arrived as a
 *  notification rather than as a rejected call (agent.error, #95), so there is
 *  no error object and no engine message standing behind it.
 *
 *  Separate from rpcErrorMessage because the fallbacks differ, and only one of
 *  them can be right here. rpcErrorMessage falls back to the engine's own
 *  message, which is the honest last resort when there IS one. There is none
 *  here: the caller has a code and nothing else, so wrapping it in a fake
 *  `{data:{reason}}` to reuse that path produced "[object Object]" on screen
 *  for any code not in the map above. Everything agent.error can send today is
 *  mapped, so this fallback is for the code some future engine change adds —
 *  which is exactly when nobody is watching this line. The code is
 *  engineering text, but it is true, and it is what a bug report needs. */
export function reasonMessage(reason: string, t: Translate): string {
  const key = REASON_MESSAGE_KEYS[reason];
  if (key) return t(key);
  return t("errors.unexpectedReason", { reason });
}

/** Human-readable text for an error raised by an engine call. */
export function rpcErrorMessage(error: unknown, t: Translate): string {
  const reason = reasonOf(error);
  if (reason) {
    const key = REASON_MESSAGE_KEYS[reason];
    // The rest of the data, when there is any, names what the sentence is about.
    const { reason: _, ...about } = (error as { data: Record<string, string> }).data;
    if (key) return Object.keys(about).length > 0 ? t(key, about) : t(key);
  }
  return String(error);
}

function codeOf(error: unknown): number | undefined {
  if (!error || typeof error !== "object") return undefined;
  const code = (error as { code?: unknown }).code;
  return typeof code === "number" ? code : undefined;
}

/** Human-readable text for a failed scene save (autosave or manual).
 *
 *  A content-version conflict — the scene changed elsewhere since the editor
 *  last read it — gets its own message, because the right next step really is
 *  different: copy the buffer somewhere safe and reload, not just retry.
 *  Matched on the engine's numeric RPC code rather than the message text,
 *  since the code is a stable contract and the English sentence isn't. */
export function saveErrorMessage(error: unknown, t: Translate): string {
  if (codeOf(error) === RPC_CODE_CONTENT_CONFLICT) return t("editor.save.conflict");
  return t("editor.save.failed");
}
