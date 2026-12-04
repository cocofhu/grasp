package apperr

import "slices"

// Codes currently translated by the API error catalog.
const (
	AgentNoBackend         = "agent_no_backend"
	BackupUnavailable      = "backup_unavailable"
	BranchInvalid          = "branch_invalid"
	BranchInvalidRepo      = "branch_invalid_repo"
	CommandContextShared   = "command_context_shared"
	CommandHasAttachments  = "command_has_attachments"
	CommitEmailInvalid     = "commit_email_invalid"
	CommitNameInvalid      = "commit_name_invalid"
	ContentRequired        = "content_required"
	CredentialUnavailable  = "credential_unavailable"
	InternalError          = "internal_error"
	NameRequired           = "name_required"
	NameTaken              = "name_taken"
	NameTooLong            = "name_too_long"
	ProjectNotFound        = "project_not_found"
	ReferenceKindInvalid   = "reference_kind_invalid"
	ReferenceLaneInvalid   = "reference_lane_invalid"
	ReferenceLimit         = "reference_limit"
	RepoDirConflict        = "repo_dir_conflict"
	RepoDirInvalid         = "repo_dir_invalid"
	RepoURLInvalid         = "repo_url_invalid"
	SelfReference          = "self_reference"
	ServiceTierUnavailable = "service_tier_unavailable"
	SessionBusy            = "session_busy"
	SessionError           = "session_error"
	SessionNotStopped      = "session_not_stopped"
	SessionRecovering      = "session_recovering"
	SessionStopped         = "session_stopped"
	SkillNotFound          = "skill_not_found"
	SkillRequired          = "skill_required"
	TitleRequired          = "title_required"
	TurnChanged            = "turn_changed"
	TurnNotFound           = "turn_not_found"
)

var codes = []string{
	AgentNoBackend,
	BackupUnavailable,
	BranchInvalid,
	BranchInvalidRepo,
	CommandContextShared,
	CommandHasAttachments,
	CommitEmailInvalid,
	CommitNameInvalid,
	ContentRequired,
	CredentialUnavailable,
	InternalError,
	NameRequired,
	NameTaken,
	NameTooLong,
	ProjectNotFound,
	ReferenceKindInvalid,
	ReferenceLaneInvalid,
	ReferenceLimit,
	RepoDirConflict,
	RepoDirInvalid,
	RepoURLInvalid,
	SelfReference,
	ServiceTierUnavailable,
	SessionBusy,
	SessionError,
	SessionNotStopped,
	SessionRecovering,
	SessionStopped,
	SkillNotFound,
	SkillRequired,
	TitleRequired,
	TurnChanged,
	TurnNotFound,
}

// Codes returns the stable codes that must have translations.
func Codes() []string { return slices.Clone(codes) }
