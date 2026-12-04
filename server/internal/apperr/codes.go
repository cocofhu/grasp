package apperr

import "slices"

// Codes currently translated by the API error catalog.
const (
	AgentModelConfigurationInvalid = "agent_model_configuration_invalid"
	AgentNoBackend                 = "agent_no_backend"
	AgentNotFound                  = "agent_not_found"
	BackupUnavailable              = "backup_unavailable"
	BranchInvalid                  = "branch_invalid"
	BranchInvalidRepo              = "branch_invalid_repo"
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
	ModelNotInConfiguration        = "model_not_in_configuration"
	ModelSwitchFailed              = "model_switch_failed"
	ModelUnavailable               = "model_unavailable"
	NameRequired                   = "name_required"
	NameTaken                      = "name_taken"
	NameTooLong                    = "name_too_long"
	PausePending                   = "pause_pending"
	ProjectNotFound                = "project_not_found"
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
	SandboxLimit                   = "sandbox_limit"
	SelfReference                  = "self_reference"
	ServiceTierUnavailable         = "service_tier_unavailable"
	SessionActive                  = "session_active"
	SessionBusy                    = "session_busy"
	SessionCloseRequired           = "session_close_required"
	SessionClosed                  = "session_closed"
	SessionError                   = "session_error"
	SessionNotFound                = "session_not_found"
	SessionNotRunning              = "session_not_running"
	SessionNotStopped              = "session_not_stopped"
	SessionRecovering              = "session_recovering"
	SessionStopped                 = "session_stopped"
	SkillNotFound                  = "skill_not_found"
	SkillRequired                  = "skill_required"
	TitleRequired                  = "title_required"
	TurnChanged                    = "turn_changed"
	TurnNotFound                   = "turn_not_found"
	VisitEnded                     = "visit_ended"
	VisitNotStarted                = "visit_not_started"
	WakeFailed                     = "wake_failed"
)

var codes = []string{
	AgentModelConfigurationInvalid,
	AgentNoBackend,
	AgentNotFound,
	BackupUnavailable,
	BranchInvalid,
	BranchInvalidRepo,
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
	ModelNotInConfiguration,
	ModelSwitchFailed,
	ModelUnavailable,
	NameRequired,
	NameTaken,
	NameTooLong,
	PausePending,
	ProjectNotFound,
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
	SandboxLimit,
	SelfReference,
	ServiceTierUnavailable,
	SessionActive,
	SessionBusy,
	SessionCloseRequired,
	SessionClosed,
	SessionError,
	SessionNotFound,
	SessionNotRunning,
	SessionNotStopped,
	SessionRecovering,
	SessionStopped,
	SkillNotFound,
	SkillRequired,
	TitleRequired,
	TurnChanged,
	TurnNotFound,
	VisitEnded,
	VisitNotStarted,
	WakeFailed,
}

// Codes returns the stable codes that must have translations.
func Codes() []string { return slices.Clone(codes) }
