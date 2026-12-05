package apperr

import "slices"

// Codes currently translated by the API error catalog.
const (
	AgentModelConfigurationInvalid = "agent_model_configuration_invalid"
	AgentNoBackend                 = "agent_no_backend"
	AgentNotFound                  = "agent_not_found"
	AlreadyDone                    = "already_done"
	AuditRequired                  = "audit_required"
	BackupUnavailable              = "backup_unavailable"
	BindingsStaleModel             = "bindings_stale_model"
	BindingsStaleRepo              = "bindings_stale_repo"
	BranchInvalid                  = "branch_invalid"
	BranchInvalidRepo              = "branch_invalid_repo"
	ClarifyQueueFull               = "clarify_queue_full"
	CommandContextShared           = "command_context_shared"
	CommandHasAttachments          = "command_has_attachments"
	CommitEmailInvalid             = "commit_email_invalid"
	CommitNameInvalid              = "commit_name_invalid"
	ConfigurationNotBound          = "configuration_not_bound"
	ConfigurationUnavailable       = "configuration_unavailable"
	ContentRequired                = "content_required"
	CredentialHostMismatch         = "credential_host_mismatch"
	CredentialInvalid              = "credential_invalid"
	CredentialMissing              = "credential_missing"
	CredentialProtocolMismatch     = "credential_protocol_mismatch"
	CredentialTokenInvalid         = "credential_token_invalid"
	CredentialUnavailable          = "credential_unavailable"
	CSRF                           = "csrf"
	EmptyReply                     = "empty_reply"
	GitHubDiscussionFailed         = "github_discussion_failed"
	GitHubDiscussionForbidden      = "github_discussion_forbidden"
	GitHubDiscussionNotFound       = "github_discussion_not_found"
	GitHubFailed                   = "github_failed"
	GitHubForbidden                = "github_forbidden"
	GitHubNotFound                 = "github_not_found"
	GitHubPageLimit                = "github_page_limit"
	GitHubQualifierScoped          = "github_qualifier_scoped"
	GitHubQualifierUnsupported     = "github_qualifier_unsupported"
	GitHubRateLimited              = "github_rate_limited"
	GitHubRequestInvalid           = "github_request_invalid"
	GitHubResponseInvalid          = "github_response_invalid"
	GitHubStatus                   = "github_status"
	GitHubTimeout                  = "github_timeout"
	GitHubUnauthorized             = "github_unauthorized"
	InvalidRequestBody             = "invalid_request_body"
	LiveUnsupported                = "live_unsupported"
	ModelNotInConfiguration        = "model_not_in_configuration"
	ModelSwitchFailed              = "model_switch_failed"
	ModelUnavailable               = "model_unavailable"
	NameRequired                   = "name_required"
	NameTaken                      = "name_taken"
	NameTooLong                    = "name_too_long"
	Nonce                          = "nonce"
	PausePending                   = "pause_pending"
	PortNotRegistered              = "port_not_registered"
	ProjectNotFound                = "project_not_found"
	QueueFull                      = "queue_full"
	RateLimited                    = "rate_limited"
	ReasoningEffortUnavailable     = "reasoning_effort_unavailable"
	ReferenceArtifactNotFound      = "reference_artifact_not_found"
	ReferenceGitHubInvalid         = "reference_github_invalid"
	ReferenceKindInvalid           = "reference_kind_invalid"
	ReferenceLaneInvalid           = "reference_lane_invalid"
	ReferenceLimit                 = "reference_limit"
	ReferenceRevisionInvalid       = "reference_revision_invalid"
	ReferenceRevisionNotFound      = "reference_revision_not_found"
	ReferenceSessionNotFound       = "reference_session_not_found"
	RepoDirConflict                = "repo_dir_conflict"
	RepoDirInvalid                 = "repo_dir_invalid"
	RepoURLInvalid                 = "repo_url_invalid"
	ReviewBusy                     = "review_busy"
	ReviewQueueFull                = "review_queue_full"
	ReviewSessionUnavailable       = "review_session_unavailable"
	ReviewValidationFailed         = "review_validation_failed"
	RunReadFailed                  = "run_read_failed"
	SandboxBridgeNotReady          = "sandbox_bridge_not_ready"
	SandboxDestroyBusy             = "sandbox_destroy_busy"
	SandboxLimit                   = "sandbox_limit"
	SandboxNotFound                = "sandbox_not_found"
	SandboxNotReady                = "sandbox_not_ready"
	SandboxNotRunning              = "sandbox_not_running"
	SandboxRecoveryFailed          = "sandbox_recovery_failed"
	SandboxSwitching               = "sandbox_switching"
	SelfReference                  = "self_reference"
	ServiceTierUnavailable         = "service_tier_unavailable"
	SessionActive                  = "session_active"
	SessionBusy                    = "session_busy"
	SessionCloseRequired           = "session_close_required"
	SessionClosed                  = "session_closed"
	SessionCold                    = "session_cold"
	SessionColdCancel              = "session_cold_cancel"
	SessionError                   = "session_error"
	SessionNotFound                = "session_not_found"
	SessionNotRunning              = "session_not_running"
	SessionNotStopped              = "session_not_stopped"
	SessionRecovering              = "session_recovering"
	SessionStopped                 = "session_stopped"
	ShareCancelDenied              = "share_cancel_denied"
	ShareChatUnsupported           = "share_chat_unsupported"
	ShareDecisionDenied            = "share_decision_denied"
	ShareLiveDenied                = "share_live_denied"
	SharePreviewUnsupported        = "share_preview_unsupported"
	ShareProcessDenied             = "share_process_denied"
	ShareReplyDenied               = "share_reply_denied"
	SkillNotFound                  = "skill_not_found"
	SkillRequired                  = "skill_required"
	SoloQueueFull                  = "solo_queue_full"
	TitleRequired                  = "title_required"
	TurnChanged                    = "turn_changed"
	TurnNotFound                   = "turn_not_found"
	UnsupportedAction              = "unsupported_action"
	VCSFailed                      = "vcs_failed"
	VCSRevisionNotFound            = "vcs_revision_not_found"
	VisitEnded                     = "visit_ended"
	VisitNotStarted                = "visit_not_started"
	VisitorRequired                = "visitor_required"
	VisitorsFull                   = "visitors_full"
	WakeFailed                     = "wake_failed"
	WorkflowReferenceRenameFailed  = "workflow_reference_rename_failed"
)

var codes = []string{
	AgentModelConfigurationInvalid,
	AgentNoBackend,
	AgentNotFound,
	AlreadyDone,
	AuditRequired,
	BackupUnavailable,
	BindingsStaleModel,
	BindingsStaleRepo,
	BranchInvalid,
	BranchInvalidRepo,
	ClarifyQueueFull,
	CommandContextShared,
	CommandHasAttachments,
	CommitEmailInvalid,
	CommitNameInvalid,
	ConfigurationNotBound,
	ConfigurationUnavailable,
	ContentRequired,
	CredentialHostMismatch,
	CredentialInvalid,
	CredentialMissing,
	CredentialProtocolMismatch,
	CredentialTokenInvalid,
	CredentialUnavailable,
	CSRF,
	EmptyReply,
	GitHubDiscussionFailed,
	GitHubDiscussionForbidden,
	GitHubDiscussionNotFound,
	GitHubFailed,
	GitHubForbidden,
	GitHubNotFound,
	GitHubPageLimit,
	GitHubQualifierScoped,
	GitHubQualifierUnsupported,
	GitHubRateLimited,
	GitHubRequestInvalid,
	GitHubResponseInvalid,
	GitHubStatus,
	GitHubTimeout,
	GitHubUnauthorized,
	InvalidRequestBody,
	LiveUnsupported,
	ModelNotInConfiguration,
	ModelSwitchFailed,
	ModelUnavailable,
	NameRequired,
	NameTaken,
	NameTooLong,
	Nonce,
	PausePending,
	PortNotRegistered,
	ProjectNotFound,
	QueueFull,
	RateLimited,
	ReasoningEffortUnavailable,
	ReferenceArtifactNotFound,
	ReferenceGitHubInvalid,
	ReferenceKindInvalid,
	ReferenceLaneInvalid,
	ReferenceLimit,
	ReferenceRevisionInvalid,
	ReferenceRevisionNotFound,
	ReferenceSessionNotFound,
	RepoDirConflict,
	RepoDirInvalid,
	RepoURLInvalid,
	ReviewBusy,
	ReviewQueueFull,
	ReviewSessionUnavailable,
	ReviewValidationFailed,
	RunReadFailed,
	SandboxBridgeNotReady,
	SandboxDestroyBusy,
	SandboxLimit,
	SandboxNotFound,
	SandboxNotReady,
	SandboxNotRunning,
	SandboxRecoveryFailed,
	SandboxSwitching,
	SelfReference,
	ServiceTierUnavailable,
	SessionActive,
	SessionBusy,
	SessionCloseRequired,
	SessionClosed,
	SessionCold,
	SessionColdCancel,
	SessionError,
	SessionNotFound,
	SessionNotRunning,
	SessionNotStopped,
	SessionRecovering,
	SessionStopped,
	ShareCancelDenied,
	ShareChatUnsupported,
	ShareDecisionDenied,
	ShareLiveDenied,
	SharePreviewUnsupported,
	ShareProcessDenied,
	ShareReplyDenied,
	SkillNotFound,
	SkillRequired,
	SoloQueueFull,
	TitleRequired,
	TurnChanged,
	TurnNotFound,
	UnsupportedAction,
	VCSFailed,
	VCSRevisionNotFound,
	VisitEnded,
	VisitNotStarted,
	VisitorRequired,
	VisitorsFull,
	WakeFailed,
	WorkflowReferenceRenameFailed,
}

// Codes returns the stable codes that must have translations.
func Codes() []string { return slices.Clone(codes) }
