package apperr

import "slices"

// Codes currently translated by the API error catalog.
const (
	AgentJSONDuplicate             = "agent_json_duplicate"
	AgentJSONInvalid               = "agent_json_invalid"
	AgentJSONMissing               = "agent_json_missing"
	AgentModelConfigurationInvalid = "agent_model_configuration_invalid"
	AgentNoBackend                 = "agent_no_backend"
	AgentNotFound                  = "agent_not_found"
	AgentProtected                 = "agent_protected"
	AlreadyDone                    = "already_done"
	AuditRequired                  = "audit_required"
	BackupUnavailable              = "backup_unavailable"
	BindingsStaleModel             = "bindings_stale_model"
	BindingsStaleRepo              = "bindings_stale_repo"
	BranchInvalid                  = "branch_invalid"
	BranchInvalidRepo              = "branch_invalid_repo"
	BrandHomeSubtitleTooLong       = "brand_home_subtitle_too_long"
	BrandProductNameTooLong        = "brand_product_name_too_long"
	BundleAgentMissing             = "bundle_agent_missing"
	BundleAgentNameInvalid         = "bundle_agent_name_invalid"
	BundleAgentRenameFailed        = "bundle_agent_rename_failed"
	BundleKindInvalid              = "bundle_kind_invalid"
	BundleManifestInvalid          = "bundle_manifest_invalid"
	BundleManifestMissing          = "bundle_manifest_missing"
	BundleNestedZIP                = "bundle_nested_zip"
	BundleRootAgentJSON            = "bundle_root_agent_json"
	BundleSchemaUnsupported        = "bundle_schema_unsupported"
	BundleSingleAgent              = "bundle_single_agent"
	BundleTooLarge                 = "bundle_too_large"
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
	ImportEdgeDangling             = "import_edge_dangling"
	ImportFieldMissing             = "import_field_missing"
	ImportJSONInvalid              = "import_json_invalid"
	ImportRolledBack               = "import_rolled_back"
	ImportSchemaUnsupported        = "import_schema_unsupported"
	InvalidRequestBody             = "invalid_request_body"
	KimiCodeAPIKeyOnly             = "kimi_code_api_key_only"
	LiveUnsupported                = "live_unsupported"
	ModelDisplayNameTooLong        = "model_display_name_too_long"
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
	SecretEnvKey                   = "secret_env_key"
	SecretPlaceholderNewKey        = "secret_placeholder_new_key"
	SecretPlaceholderPublicValue   = "secret_placeholder_public_value"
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
	SettingAboveMax                = "setting_above_max"
	SettingBelowMin                = "setting_below_min"
	SettingMemoryTooSmall          = "setting_memory_too_small"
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
	SSHKeyExists                   = "ssh_key_exists"
	SSHKeyInvalid                  = "ssh_key_invalid"
	SSHKeyLimit                    = "ssh_key_limit"
	SSHKeyNotFound                 = "ssh_key_not_found"
	SSHKeyRSATooShort              = "ssh_key_rsa_too_short"
	SSHKeyTypeUnsupported          = "ssh_key_type_unsupported"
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
	WorkflowAgentsDeleted          = "workflow_agents_deleted"
	WorkflowNameExists             = "workflow_name_exists"
	WorkflowNameRequired           = "workflow_name_required"
	WorkflowReferenceRenameFailed  = "workflow_reference_rename_failed"
	WorkflowRepoNotFound           = "workflow_repo_not_found"
	WorkspaceFileTooLarge          = "workspace_file_too_large"
	WorkspaceNameRequired          = "workspace_name_required"
	ZIPInvalid                     = "zip_invalid"
	ZIPPathInvalid                 = "zip_path_invalid"
	ZIPReadFailed                  = "zip_read_failed"
)

var codes = []string{
	AgentJSONDuplicate,
	AgentJSONInvalid,
	AgentJSONMissing,
	AgentModelConfigurationInvalid,
	AgentNoBackend,
	AgentNotFound,
	AgentProtected,
	AlreadyDone,
	AuditRequired,
	BackupUnavailable,
	BindingsStaleModel,
	BindingsStaleRepo,
	BranchInvalid,
	BranchInvalidRepo,
	BrandHomeSubtitleTooLong,
	BrandProductNameTooLong,
	BundleAgentMissing,
	BundleAgentNameInvalid,
	BundleAgentRenameFailed,
	BundleKindInvalid,
	BundleManifestInvalid,
	BundleManifestMissing,
	BundleNestedZIP,
	BundleRootAgentJSON,
	BundleSchemaUnsupported,
	BundleSingleAgent,
	BundleTooLarge,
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
	ImportEdgeDangling,
	ImportFieldMissing,
	ImportJSONInvalid,
	ImportRolledBack,
	ImportSchemaUnsupported,
	InvalidRequestBody,
	KimiCodeAPIKeyOnly,
	LiveUnsupported,
	ModelDisplayNameTooLong,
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
	SecretEnvKey,
	SecretPlaceholderNewKey,
	SecretPlaceholderPublicValue,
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
	SettingAboveMax,
	SettingBelowMin,
	SettingMemoryTooSmall,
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
	SSHKeyExists,
	SSHKeyInvalid,
	SSHKeyLimit,
	SSHKeyNotFound,
	SSHKeyRSATooShort,
	SSHKeyTypeUnsupported,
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
	WorkflowAgentsDeleted,
	WorkflowNameExists,
	WorkflowNameRequired,
	WorkflowReferenceRenameFailed,
	WorkflowRepoNotFound,
	WorkspaceFileTooLarge,
	WorkspaceNameRequired,
	ZIPInvalid,
	ZIPPathInvalid,
	ZIPReadFailed,
}

// Codes returns the stable codes that must have translations.
func Codes() []string { return slices.Clone(codes) }
