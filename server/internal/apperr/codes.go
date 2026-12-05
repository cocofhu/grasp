package apperr

import "slices"

// Codes currently translated by the API error catalog.
const (
	AgentJSONDuplicate             = "agent_json_duplicate"
	AgentJSONInvalid               = "agent_json_invalid"
	AgentJSONMissing               = "agent_json_missing"
	AgentLanguageInvalid           = "agent_language_invalid"
	AgentModelConfigurationInvalid = "agent_model_configuration_invalid"
	AgentNoBackend                 = "agent_no_backend"
	AgentNoCapabilities            = "agent_no_capabilities"
	AgentNotFound                  = "agent_not_found"
	AgentProtected                 = "agent_protected"
	AlreadyDone                    = "already_done"
	AnnotationFieldRequired        = "annotation_field_required"
	AnnotationScreenshotInvalid    = "annotation_screenshot_invalid"
	AnnotationSeqDuplicate         = "annotation_seq_duplicate"
	AnnotationSeqInvalid           = "annotation_seq_invalid"
	ArtifactConflict               = "artifact_conflict"
	ArtifactInvalid                = "artifact_invalid"
	ArtifactNameInvalid            = "artifact_name_invalid"
	ArtifactNotFound               = "artifact_not_found"
	ArtifactReadonly               = "artifact_readonly"
	ArtifactRunEnded               = "artifact_run_ended"
	ArtifactRunRunning             = "artifact_run_running"
	ArtifactSessionBusy            = "artifact_session_busy"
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
	ChoiceAlreadySubmitted         = "choice_already_submitted"
	ClarifyPending                 = "clarify_pending"
	ClarifyQueueFull               = "clarify_queue_full"
	ClarifyVisitEnded              = "clarify_visit_ended"
	CodexLoginFileAPIKey           = "codex_login_file_api_key"
	CodexLoginFileEmpty            = "codex_login_file_empty"
	CodexLoginFileInvalid          = "codex_login_file_invalid"
	CodexLoginFileNoRefreshToken   = "codex_login_file_no_refresh_token"
	CommandContextShared           = "command_context_shared"
	CommandHasAttachments          = "command_has_attachments"
	CommitEmailInvalid             = "commit_email_invalid"
	CommitNameInvalid              = "commit_name_invalid"
	ConfigurationNotBound          = "configuration_not_bound"
	ConfigurationUnavailable       = "configuration_unavailable"
	ConfirmIncomplete              = "confirm_incomplete"
	ConfirmTurnTimeout             = "confirm_turn_timeout"
	ContentRequired                = "content_required"
	CredentialHostMismatch         = "credential_host_mismatch"
	CredentialInvalid              = "credential_invalid"
	CredentialMissing              = "credential_missing"
	CredentialProtocolMismatch     = "credential_protocol_mismatch"
	CredentialTokenInvalid         = "credential_token_invalid"
	CredentialUnavailable          = "credential_unavailable"
	CSRF                           = "csrf"
	DiagnosticsBusy                = "diagnostics_busy"
	DiagnosticsForbidden           = "diagnostics_forbidden"
	DiagnosticsInvalidOptions      = "diagnostics_invalid_options"
	DiagnosticsUnavailable         = "diagnostics_unavailable"
	EmptyReply                     = "empty_reply"
	GateArtifactNotPrimary         = "gate_artifact_not_primary"
	GateFormRequired               = "gate_form_required"
	GateRunNotWaiting              = "gate_run_not_waiting"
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
	LaunchModelNotClarify          = "launch_model_not_clarify"
	LaunchModelUnverifiable        = "launch_model_unverifiable"
	LiveBusy                       = "live_busy"
	LiveDisabled                   = "live_disabled"
	LiveDuplicate                  = "live_duplicate"
	LiveOpen                       = "live_open"
	LiveRetryUnsupported           = "live_retry_unsupported"
	LiveScanFailed                 = "live_scan_failed"
	LiveUnsupported                = "live_unsupported"
	ModelDisplayNameTooLong        = "model_display_name_too_long"
	ModelNotInConfiguration        = "model_not_in_configuration"
	ModelSwitchFailed              = "model_switch_failed"
	ModelUnavailable               = "model_unavailable"
	NameRequired                   = "name_required"
	NameTaken                      = "name_taken"
	NameTooLong                    = "name_too_long"
	NodeAgentDeleted               = "node_agent_deleted"
	NodeAgentMissing               = "node_agent_missing"
	NodeAgentUnset                 = "node_agent_unset"
	Nonce                          = "nonce"
	PausePending                   = "pause_pending"
	PortNotRegistered              = "port_not_registered"
	ProjectNotFound                = "project_not_found"
	QueueFull                      = "queue_full"
	RateLimited                    = "rate_limited"
	ReactReviewUnsupported         = "react_review_unsupported"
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
	ResumeAdmissionFailed          = "resume_admission_failed"
	ResumeNoHistory                = "resume_no_history"
	ResumeNoNode                   = "resume_no_node"
	ResumeNodeMissing              = "resume_node_missing"
	ResumeStatusInvalid            = "resume_status_invalid"
	RetryNothing                   = "retry_nothing"
	ReviewBusy                     = "review_busy"
	ReviewPending                  = "review_pending"
	ReviewProducerMissing          = "review_producer_missing"
	ReviewProducerUnknown          = "review_producer_unknown"
	ReviewQueueFull                = "review_queue_full"
	ReviewSessionEnded             = "review_session_ended"
	ReviewSessionUnavailable       = "review_session_unavailable"
	ReviewValidationFailed         = "review_validation_failed"
	RunExecuting                   = "run_executing"
	RunInputRequired               = "run_input_required"
	RunNotFound                    = "run_not_found"
	RunReadFailed                  = "run_read_failed"
	RunRepoDeleted                 = "run_repo_deleted"
	RunRepoUnbound                 = "run_repo_unbound"
	SandboxAbortFailed             = "sandbox_abort_failed"
	SandboxBridgeNotReady          = "sandbox_bridge_not_ready"
	SandboxBusy                    = "sandbox_busy"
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
	VisitorUnsupported             = "visitor_unsupported"
	VisitorsFull                   = "visitors_full"
	WakeFailed                     = "wake_failed"
	WorkflowAgentsDeleted          = "workflow_agents_deleted"
	WorkflowLanguageInvalid        = "workflow_language_invalid"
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
	AgentLanguageInvalid,
	AgentModelConfigurationInvalid,
	AgentNoBackend,
	AgentNoCapabilities,
	AgentNotFound,
	AgentProtected,
	AlreadyDone,
	AnnotationFieldRequired,
	AnnotationScreenshotInvalid,
	AnnotationSeqDuplicate,
	AnnotationSeqInvalid,
	ArtifactConflict,
	ArtifactInvalid,
	ArtifactNameInvalid,
	ArtifactNotFound,
	ArtifactReadonly,
	ArtifactRunEnded,
	ArtifactRunRunning,
	ArtifactSessionBusy,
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
	ChoiceAlreadySubmitted,
	ClarifyPending,
	ClarifyQueueFull,
	ClarifyVisitEnded,
	CodexLoginFileAPIKey,
	CodexLoginFileEmpty,
	CodexLoginFileInvalid,
	CodexLoginFileNoRefreshToken,
	CommandContextShared,
	CommandHasAttachments,
	CommitEmailInvalid,
	CommitNameInvalid,
	ConfigurationNotBound,
	ConfigurationUnavailable,
	ConfirmIncomplete,
	ConfirmTurnTimeout,
	ContentRequired,
	CredentialHostMismatch,
	CredentialInvalid,
	CredentialMissing,
	CredentialProtocolMismatch,
	CredentialTokenInvalid,
	CredentialUnavailable,
	CSRF,
	DiagnosticsBusy,
	DiagnosticsForbidden,
	DiagnosticsInvalidOptions,
	DiagnosticsUnavailable,
	EmptyReply,
	GateArtifactNotPrimary,
	GateFormRequired,
	GateRunNotWaiting,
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
	LaunchModelNotClarify,
	LaunchModelUnverifiable,
	LiveBusy,
	LiveDisabled,
	LiveDuplicate,
	LiveOpen,
	LiveRetryUnsupported,
	LiveScanFailed,
	LiveUnsupported,
	ModelDisplayNameTooLong,
	ModelNotInConfiguration,
	ModelSwitchFailed,
	ModelUnavailable,
	NameRequired,
	NameTaken,
	NameTooLong,
	NodeAgentDeleted,
	NodeAgentMissing,
	NodeAgentUnset,
	Nonce,
	PausePending,
	PortNotRegistered,
	ProjectNotFound,
	QueueFull,
	RateLimited,
	ReactReviewUnsupported,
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
	ResumeAdmissionFailed,
	ResumeNoHistory,
	ResumeNoNode,
	ResumeNodeMissing,
	ResumeStatusInvalid,
	RetryNothing,
	ReviewBusy,
	ReviewPending,
	ReviewProducerMissing,
	ReviewProducerUnknown,
	ReviewQueueFull,
	ReviewSessionEnded,
	ReviewSessionUnavailable,
	ReviewValidationFailed,
	RunExecuting,
	RunInputRequired,
	RunNotFound,
	RunReadFailed,
	RunRepoDeleted,
	RunRepoUnbound,
	SandboxAbortFailed,
	SandboxBridgeNotReady,
	SandboxBusy,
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
	VisitorUnsupported,
	VisitorsFull,
	WakeFailed,
	WorkflowAgentsDeleted,
	WorkflowLanguageInvalid,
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
