package rpc

import (
	"encoding/json"
	"errors"
)

// Reason codes name a failure the UI is expected to explain in the reader's
// own language. The Message on a MethodError stays English for logs and for
// clients that do not recognise the code; the code is what gets translated.
//
// Engine-side translation was the other option and is the wrong one here: the
// desktop app already carries a ko/en/ja catalogue, and Korean strings baked
// into handlers leak Korean to English and Japanese readers.
const (
	ReasonAIDataSharingConsentRequired = "ai_data_sharing_consent_required"
	ReasonMCPPortInUse                 = "mcp_port_in_use"
	ReasonMCPConsentRequired           = "mcp_consent_required"

	// The "not found" family. These are the failures a writer actually meets:
	// a scene deleted in another window, a character an agent removed, a
	// thread that went with the work it belonged to. The rest of the engine's
	// InvalidParams messages ("id required") only fire on a malformed call and
	// stay English for logs.
	ReasonNodeNotFound         = "node_not_found"
	ReasonProjectNotFound      = "project_not_found"
	ReasonImageNotFound        = "image_not_found"
	ReasonImageTooLarge        = "image_too_large"
	ReasonUnsupportedImageType = "unsupported_image_type"
	ReasonTooManyImages        = "too_many_images"
	ReasonEntityNotFound       = "entity_not_found"
	// A name or alias another element of the work already goes by. The data
	// carries the term and that element's name beside the reason.
	ReasonEntityNameTaken    = "entity_name_taken"
	ReasonEntityNameRequired = "entity_name_required"

	// Style rules the writer typed that the engine will not store (#162).
	// It refuses rather than trims, so these are things a writer meets and
	// has to be told in their own language.
	ReasonStyleTooManyPhrases = "style_too_many_phrases"
	ReasonStylePhraseTooLong  = "style_phrase_too_long"
	ReasonStyleSentenceLimit  = "style_sentence_limit"
	ReasonStyleAnchorInvalid  = "style_anchor_invalid"
	// Approving a style profile draft (#163): the draft another window
	// already dealt with, an approval the writer emptied, and notes that
	// would outgrow what a story brief carries.
	ReasonStyleNoDraft = "style_no_draft"
	// A correction example that is not in this work, or whose decision does
	// not apply to its status.
	ReasonStyleCorrectionNotFound   = "style_correction_not_found"
	ReasonStyleCorrectionTransition = "style_correction_transition"
	ReasonStyleProfileEmpty         = "style_profile_empty"
	ReasonStyleNotesTooLong         = "style_notes_too_long"
	// The writer's default style notes, or an approved draft of them, would
	// be over their 1,000-character limit (#182).
	ReasonStyleWriterNotesTooLong = "style_writer_notes_too_long"

	// The writer's own direction (story-assist Phase 1): limits are refused
	// rather than trimmed, the same reason style's are above.
	ReasonDirectionFocusTooLong = "direction_focus_too_long"
	ReasonDirectionGoalTooLong  = "direction_goal_too_long"
	ReasonDirectionTooManyItems = "direction_too_many_items"
	ReasonDirectionItemTooLong  = "direction_item_too_long"
	ReasonDirectionNotScene     = "direction_not_scene"

	// Continuity checks (story-assist Phase 2). An observation's status can
	// go stale under the writer's own hands — another window resolved it,
	// or a fresh check replaced it — while this one still shows the open
	// action buttons, so this is a failure a writer actually meets.
	ReasonContinuityObservationNotFound = "continuity_observation_not_found"
	ReasonContinuityObservationReplaced = "continuity_observation_replaced"

	// forecast.select naming a forecast id that does not exist (story-assist
	// Phase 4) — deleted, or from another work.
	ReasonForecastNotFound = "forecast_not_found"

	ReasonThreadNotFound       = "thread_not_found"
	ReasonBeatNotFound         = "beat_not_found"
	ReasonRelationshipNotFound = "relationship_not_found"
	// relationships.change (#386) at or before where the relationship
	// starts, or on a row a later change already ended.
	ReasonRelationshipChangeBeforeStart = "relationship_change_before_start"
	ReasonRelationshipAlreadyChanged    = "relationship_already_changed"
	ReasonNoteNotFound                  = "note_not_found"
	ReasonFactCardNotFound              = "fact_card_not_found"

	// The built-in agent's provider layer (#90). The first two are states the
	// settings pane fixes; the rest are what the provider said, reduced to
	// something the reader can act on. The provider's raw body stays in the
	// English Message for logs and never becomes UI text.
	//
	// Unreachable means the network never got an answer. A timeout, a request
	// the provider refused (4xx) and an outage on its side (5xx) each have
	// their own code: all of them used to read "check your internet
	// connection", which sent a writer with a working connection looking for
	// a fault they did not have.
	ReasonProviderNotConfigured   = "provider_not_configured"
	ReasonProviderConsentRequired = "provider_consent_required"
	ReasonProviderAuthFailed      = "provider_auth_failed"
	ReasonProviderRateLimited     = "provider_rate_limited"
	ReasonProviderUnreachable     = "provider_unreachable"
	ReasonProviderTimeout         = "provider_timeout"
	ReasonProviderRejected        = "provider_rejected"
	ReasonProviderUnavailable     = "provider_unavailable"
	// A rejection that names the model: this account or plan is not served
	// the one asked for. Its own code because the fix is a different model,
	// not a retry.
	ReasonProviderModelUnsupported = "provider_model_unsupported"
	// The Claude Code CLI is older than the model needs. Its own code because
	// the fix is updating the CLI, which the settings pane can do.
	ReasonProviderCLIOutdated = "provider_cli_outdated"
	// `claude update` itself failed: a permissions problem on the install,
	// or no connection.
	ReasonProviderCLIUpdateFailed = "provider_cli_update_failed"
	// Antigravity's agy answered, but named none of the Google models Linetta
	// offers through it. Its own code because the fix is updating agy, not
	// signing in again or retrying.
	ReasonProviderNoGoogleModels = "provider_no_google_models"
	// The Linetta trial (docs/plans/trial): the Works account has used its
	// tokens, or the site is not taking trial requests right now. Their own
	// codes because the fix is the writer's own provider, not a retry.
	ReasonProviderTrialExhausted = "provider_trial_exhausted"
	ReasonProviderTrialPaused    = "provider_trial_paused"

	// Illustration drawing. The provider's credential and the failures above
	// are shared with the agent; these are what only drawing has. Off: no
	// image provider chosen. Model required: Gemini has no default image
	// model. Refused: a policy block, where the same prompt will not pass on
	// retry. Billing required: a Gemini key from a free-tier project, which
	// has no image quota at all — a rate limit it is not.
	ReasonImageGenerationOff     = "image_generation_off"
	ReasonImageConsentRequired   = "image_consent_required"
	ReasonImageModelRequired     = "image_model_required"
	ReasonImageRefused           = "image_refused"
	ReasonImageBillingRequired   = "image_billing_required"
	ReasonIllustrationNotFound   = "illustration_not_found"
	ReasonIllustrationTooLarge   = "illustration_too_large"
	ReasonTooManyIllustrations   = "too_many_illustrations"
	ReasonIllustrationBadContent = "illustration_bad_content"
	ReasonIllustrationInUse      = "illustration_in_use"
	// The picture is the work's cover on Linetta Works.
	ReasonIllustrationIsCover = "illustration_is_cover"
	// The picture stands for a scene or an episode (illustration Phase 4.3).
	ReasonIllustrationIsRepresentative = "illustration_is_representative"
	// Pictures an agent asked for (illustration Phase 4).
	ReasonIllustrationRequestNotFound = "illustration_request_not_found"
	// Already approved, rejected or cancelled (another window, say).
	ReasonIllustrationRequestDecided  = "illustration_request_decided"
	ReasonTooManyIllustrationRequests = "too_many_illustration_requests"

	// The Codex login (#92). The message has to name the two ports, because
	// the fix is closing whatever holds them — usually a Codex CLI login. A
	// failed login attempt is not an RPC error at all — codex.login_status
	// reports it as a Status field instead (see codexauth.Status.LoginFailed)
	// — so this is the only Codex reason code.
	ReasonCodexPortInUse = "codex_port_in_use"

	// The built-in agent's loop (#93). Busy is a state the writer resolves by
	// waiting or pressing stop; the iteration limit means the agent was cut
	// off mid-task and the reply says how far it got.
	ReasonAgentBusy           = "agent_busy"
	ReasonAgentIterationLimit = "agent_iteration_limit"

	// A panic inside the turn goroutine (#93 fix round 1). The turn ends
	// instead of taking the engine process down with it; the raw panic
	// value stays in the English Message for logs.
	ReasonAgentInternalError = "agent_internal_error"

	// A turn that ended without the model finishing. Truncated: the provider
	// cut the response off at its output ceiling. Empty: the last response
	// carried neither text nor a tool call. Both used to end as agent.done,
	// which the panel drew as nothing at all.
	ReasonAgentOutputTruncated = "agent_output_truncated"
	ReasonAgentEmptyReply      = "agent_empty_reply"

	// Images attached to a panel message. Invalid: too many, too large, or
	// not a picture. Unsupported: the selected provider (the Claude Code
	// CLI) takes the message as text only.
	ReasonAgentAttachmentInvalid     = "agent_attachment_invalid"
	ReasonAgentAttachmentUnsupported = "agent_attachment_unsupported"

	// agent.undo asking to revert a batch that has fallen out of the
	// in-memory undo window (#93 fix round 1). This is not "not found" in the
	// writer-did-something-wrong sense — storyops keeps only the last few
	// batches, so a restart or a handful of later turns is enough to age one
	// out on its own. The writer can still reach the same change through
	// snapshot history.
	ReasonAgentUndoUnavailable = "agent_undo_unavailable"
	// agent.organize (#387): the trial does not run it, this build has no
	// suggestions inbox, or the node is in no episode.
	ReasonOrganizeTrial        = "organize_trial"
	ReasonOrganizeUnavailable  = "organize_unavailable"
	ReasonOrganizeNotInEpisode = "organize_not_in_episode"
	// agent.world_edit: Story World's AI button, on the trial or with Check &
	// propose off.
	ReasonWorldEditTrial       = "world_edit_trial"
	ReasonWorldEditUnavailable = "world_edit_unavailable"
	// search.semantic_enable on a build that cannot run the model (#384).
	ReasonSemanticUnsupported = "semantic_unsupported"

	// proposals.undo asking to revert a structural batch (story-assist
	// Phase 4's purpose=forecast outline-reflection) that has aged out of
	// storyops' in-memory undo window, or was already undone. Unlike
	// ReasonAgentUndoUnavailable there is no snapshot fallback — a
	// structural batch has no per-scene snapshot — so this gets its own
	// message rather than reusing that one's "restore from snapshot
	// history" wording.
	ReasonProposalsUndoUnavailable = "proposals_undo_unavailable"

	// Publishing to Linetta Works (Phase 3). Most are the site's own error
	// codes (docs/api.md in linetta-artworks) carried through; the site's
	// Korean message stays in the English Message for logs. The rest are
	// refusals the engine makes before anything is sent.
	//
	// Unauthorized is the site saying the token no longer works — the
	// writer disconnected this device from their profile — and the engine
	// has already forgotten it by the time the pane hears this. Not
	// connected is the engine never having had one.
	ReasonPublishNotConnected      = "publish_not_connected"
	ReasonPublishConsentRequired   = "publish_consent_required"
	ReasonPublishUnauthorized      = "publish_unauthorized"
	ReasonPublishNotEnabled        = "publish_not_enabled"
	ReasonPublishQuotaExceeded     = "publish_quota_exceeded"
	ReasonPublishTooLarge          = "publish_too_large"
	ReasonPublishInvalidSlug       = "publish_invalid_slug"
	ReasonPublishSlugTaken         = "publish_slug_taken"
	ReasonPublishWorkNotRegistered = "publish_work_not_registered"
	ReasonPublishEpisodeNotFound   = "publish_episode_not_found"
	ReasonPublishRateLimited       = "publish_rate_limited"
	ReasonPublishUnreachable       = "publish_unreachable"
	ReasonPublishTimeout           = "publish_timeout"
	ReasonPublishUnavailable       = "publish_unavailable"
	ReasonPublishRejected          = "publish_rejected"
	ReasonPublishNotEpisode        = "publish_not_episode"
	ReasonPublishEmptyEpisode      = "publish_empty_episode"
	ReasonPublishBlurbRequired     = "publish_blurb_required"
	// A picture in the episode is bigger than the site takes.
	ReasonPublishImageTooLarge = "publish_image_too_large"
	// The episode shows more pictures than the site takes (per episode or
	// per work).
	ReasonPublishTooManyImages = "publish_too_many_images"
	// More sheets are turned on than the site takes for one work.
	ReasonPublishTooManySheets = "publish_too_many_sheets"
	// The writer answered a publish approval that had already timed out or
	// whose agent call gave up (#238).
	ReasonPublishApprovalGone = "publish_approval_gone"
	// The site's operator hid the work; the writer cannot change whether
	// readers see it.
	ReasonPublishHiddenByOperator = "publish_hidden_by_operator"
	// The site does not have the route yet (an older Linetta Works).
	ReasonPublishNotSupported = "publish_not_supported"
)

// The BYOK summarizer (#135).
const (
	// The writer has not switched provider summaries on in Settings.
	ReasonSummarizerOff = "summarizer_off"
	// The work has no summaries yet to write a synopsis from.
	ReasonSynopsisNothingToSummarize = "synopsis_nothing_to_summarize"
)

// The private vault on Linetta Works (Phase 11). As with publishing, most are the
// site's codes carried through. Conflict means another device pushed first, and
// LocalChanges that a pull would overwrite work this device has not pushed.
// NoKey, BadKey, WrongKey, KeyExists and KeyRequired are all about the recovery
// key, and each asks the writer for something different. KeyUnavailable is a
// secret store that exists and refused, which is not the same as no key.
const (
	ReasonVaultNotConnected    = "vault_not_connected"
	ReasonVaultConsentRequired = "vault_consent_required"
	ReasonVaultNoKey           = "vault_no_key"
	ReasonVaultBadKey          = "vault_bad_key"
	ReasonVaultWrongKey        = "vault_wrong_key"
	ReasonVaultKeyExists       = "vault_key_exists"
	ReasonVaultKeyRequired     = "vault_key_required"
	ReasonVaultKeyUnavailable  = "vault_key_unavailable"
	ReasonVaultUnauthorized    = "vault_unauthorized"
	ReasonVaultNotEnabled      = "vault_not_enabled"
	ReasonVaultTermsOutdated   = "vault_terms_outdated"
	ReasonVaultQuotaExceeded   = "vault_quota_exceeded"
	ReasonVaultTooLarge        = "vault_too_large"
	ReasonVaultConflict        = "vault_conflict"
	ReasonVaultLocalChanges    = "vault_local_changes"
	ReasonVaultDamaged         = "vault_damaged"
	ReasonVaultNewerVersion    = "vault_newer_version"
	ReasonVaultWorkNotFound    = "vault_work_not_found"
	ReasonVaultItemNotFound    = "vault_item_not_found"
	ReasonVaultRevisionGone    = "vault_revision_gone"
	ReasonVaultInProgress      = "vault_in_progress"
	ReasonVaultRateLimited     = "vault_rate_limited"
	ReasonVaultUnreachable     = "vault_unreachable"
	ReasonVaultTimeout         = "vault_timeout"
	ReasonVaultUnavailable     = "vault_unavailable"
	ReasonVaultRejected        = "vault_rejected"
	// A synced folder delivered a revision ahead of its blobs. It sorts itself
	// out on a later run.
	ReasonVaultPending = "vault_pending"
	// The chosen folder or repository is not set up or not there.
	ReasonSyncTargetMissing = "sync_target_missing"
	// Git refused a step, or a conflict needs the writer's hands.
	ReasonSyncTargetFailed = "sync_target_failed"
)

// NotFound builds the error for a record the caller asked for and the engine
// could not find. Message stays English for logs; reason is what gets
// translated (see apps/desktop/src/lib/rpcMessage.ts).
func NotFound(reason, message string) *MethodError {
	return &MethodError{Code: CodeInvalidParams, Message: message, Data: ReasonData(reason)}
}

// ReasonData builds the MethodError Data payload carrying a reason code.
func ReasonData(reason string) json.RawMessage {
	encoded, err := json.Marshal(struct {
		Reason string `json:"reason"`
	}{Reason: reason})
	if err != nil {
		return nil
	}
	return encoded
}

// ReasonError carries a reason code out of a package that does not build
// MethodErrors itself (internal/provider must not know about JSON-RPC).
// Handlers turn it into one with MethodErrorFrom.
type ReasonError struct {
	Reason string
	Err    error
}

func (e *ReasonError) Error() string {
	if e.Err == nil {
		return e.Reason
	}
	return e.Reason + ": " + e.Err.Error()
}

func (e *ReasonError) Unwrap() error { return e.Err }

// MethodErrorFrom maps any error to a MethodError: a ReasonError anywhere in
// the chain becomes an InvalidParams error carrying its reason; anything else
// is an internal error with the message alone.
func MethodErrorFrom(err error) *MethodError {
	if err == nil {
		return &MethodError{Code: CodeInternalError}
	}
	var re *ReasonError
	if errors.As(err, &re) {
		return &MethodError{Code: CodeInvalidParams, Message: err.Error(), Data: ReasonData(re.Reason)}
	}
	return &MethodError{Code: CodeInternalError, Message: err.Error()}
}
