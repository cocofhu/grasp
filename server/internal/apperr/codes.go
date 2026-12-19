package apperr

import "slices"

// Code is a stable API error code. Declare every value in codes.go; the
// browser translates it from web/src/locales/*/errors.json.
//
//grasp:enum
type Code string

// Codes currently translated by the API error catalog.
const (
	AccessDenied                   Code = "access_denied"
	AccountExists                  Code = "account_exists"
	AccountNotFound                Code = "account_not_found"
	AdminRequired                  Code = "admin_required"
	AgentBackendInvalid            Code = "agent_backend_invalid"
	AgentInvalid                   Code = "agent_invalid"
	AgentJSONDuplicate             Code = "agent_json_duplicate"
	AgentJSONInvalid               Code = "agent_json_invalid"
	AgentJSONMissing               Code = "agent_json_missing"
	AgentLanguageInvalid           Code = "agent_language_invalid"
	AgentModelConfigurationInvalid Code = "agent_model_configuration_invalid"
	AgentNameInvalid               Code = "agent_name_invalid"
	AgentNameTaken                 Code = "agent_name_taken"
	AgentNoBackend                 Code = "agent_no_backend"
	AgentNotFound                  Code = "agent_not_found"
	AgentProtected                 Code = "agent_protected"
	AgentServiceUnavailable        Code = "agent_service_unavailable"
	AgentTargetNameRequired        Code = "agent_target_name_required"
	AgentToolUngrantable           Code = "agent_tool_ungrantable"
	AgentZIPBudgetExceeded         Code = "agent_zip_budget_exceeded"
	AliasTaken                     Code = "alias_taken"
	APIServiceUnavailable          Code = "api_service_unavailable"
	ArtifactFileUnavailable        Code = "artifact_file_unavailable"
	ArtifactNotFound               Code = "artifact_not_found"
	ArtifactPackUnavailable        Code = "artifact_pack_unavailable"
	ArtifactRecordNotFound         Code = "artifact_record_not_found"
	ArtifactRevisionInvalid        Code = "artifact_revision_invalid"
	ArtifactServiceUnavailable     Code = "artifact_service_unavailable"
	ArtifactVersionNotFound        Code = "artifact_version_not_found"
	AttachmentNotFound             Code = "attachment_not_found"
	AuditExportFailed              Code = "audit_export_failed"
	AuditFormatInvalid             Code = "audit_format_invalid"
	AuditFromInvalid               Code = "audit_from_invalid"
	AuditToInvalid                 Code = "audit_to_invalid"
	AuditUnavailable               Code = "audit_unavailable"
	AuditViewDenied                Code = "audit_view_denied"
	AuthenticationRequired         Code = "authentication_required"
	AuthUnavailable                Code = "auth_unavailable"
	BackupUnavailable              Code = "backup_unavailable"
	BlobIDInvalid                  Code = "blob_id_invalid"
	BlobReadFailed                 Code = "blob_read_failed"
	BlobStoreUnavailable           Code = "blob_store_unavailable"
	BodyTooLarge                   Code = "body_too_large"
	BranchInvalid                  Code = "branch_invalid"
	BranchInvalidRepo              Code = "branch_invalid_repo"
	BrandHomeSubtitleTooLong       Code = "brand_home_subtitle_too_long"
	BrandProductNameTooLong        Code = "brand_product_name_too_long"
	BundleAgentMissing             Code = "bundle_agent_missing"
	BundleAgentNameInvalid         Code = "bundle_agent_name_invalid"
	BundleAgentRenameFailed        Code = "bundle_agent_rename_failed"
	BundleKindInvalid              Code = "bundle_kind_invalid"
	BundleManifestInvalid          Code = "bundle_manifest_invalid"
	BundleManifestMissing          Code = "bundle_manifest_missing"
	BundleNestedZIP                Code = "bundle_nested_zip"
	BundleRootAgentJSON            Code = "bundle_root_agent_json"
	BundleSchemaUnsupported        Code = "bundle_schema_unsupported"
	BundleSingleAgent              Code = "bundle_single_agent"
	BundleTooLarge                 Code = "bundle_too_large"
	ClientMessageIDInvalid         Code = "client_message_id_invalid"
	CodexDeviceInvalidTarget       Code = "codex_device_invalid_target"
	CodexDeviceLoginDisabled       Code = "codex_device_login_disabled"
	CodexDeviceNotEnabled          Code = "codex_device_not_enabled"
	CodexLoginFileAPIKey           Code = "codex_login_file_api_key"
	CodexLoginFileEmpty            Code = "codex_login_file_empty"
	CodexLoginFileInvalid          Code = "codex_login_file_invalid"
	CodexLoginFileNoRefreshToken   Code = "codex_login_file_no_refresh_token"
	CodexSignInUpstreamFailed      Code = "codex_sign_in_upstream_failed"
	CommandContextShared           Code = "command_context_shared"
	CommandHasAttachments          Code = "command_has_attachments"
	CommitEmailInvalid             Code = "commit_email_invalid"
	CommitNameInvalid              Code = "commit_name_invalid"
	ConfigurationNotBound          Code = "configuration_not_bound"
	ConfigurationUnavailable       Code = "configuration_unavailable"
	ContentRequired                Code = "content_required"
	CredentialEnvKeyInvalid        Code = "credential_env_key_invalid"
	CredentialHostInvalid          Code = "credential_host_invalid"
	CredentialHostMismatch         Code = "credential_host_mismatch"
	CredentialInvalid              Code = "credential_invalid"
	CredentialKnownHostsInvalid    Code = "credential_known_hosts_invalid"
	CredentialMissing              Code = "credential_missing"
	CredentialNameRequired         Code = "credential_name_required"
	CredentialNotFound             Code = "credential_not_found"
	CredentialProtocolMismatch     Code = "credential_protocol_mismatch"
	CredentialPurposeInvalid       Code = "credential_purpose_invalid"
	CredentialTargetRequired       Code = "credential_target_required"
	CredentialTokenInvalid         Code = "credential_token_invalid"
	CredentialTypeRequired         Code = "credential_type_required"
	CredentialUnavailable          Code = "credential_unavailable"
	CrossOriginSessionRequest      Code = "cross_origin_session_request"
	CSRF                           Code = "csrf"
	CurrentPasswordIncorrect       Code = "current_password_incorrect"
	DashboardUnavailable           Code = "dashboard_unavailable"
	DesktopControlUnavailable      Code = "desktop_control_unavailable"
	DesktopHolderInvalid           Code = "desktop_holder_invalid"
	DesktopPreviewUnavailable      Code = "desktop_preview_unavailable"
	DesktopStatusUnavailable       Code = "desktop_status_unavailable"
	DeviceLoginSessionNotFound     Code = "device_login_session_not_found"
	DirectPreviewUnavailable       Code = "direct_preview_unavailable"
	DoctorSessionNotFound          Code = "doctor_session_not_found"
	EmbedSessionFailed             Code = "embed_session_failed"
	EmbedSessionInvalid            Code = "embed_session_invalid"
	EmbedTicketFailed              Code = "embed_ticket_failed"
	EmbedTicketInvalid             Code = "embed_ticket_invalid"
	EmbedUnavailable               Code = "embed_unavailable"
	FeedbackContentRequired        Code = "feedback_content_required"
	GitHubDeviceInvalidTarget      Code = "github_device_invalid_target"
	GitHubDeviceLoginDisabled      Code = "github_device_login_disabled"
	GitHubDiscussionFailed         Code = "github_discussion_failed"
	GitHubDiscussionForbidden      Code = "github_discussion_forbidden"
	GitHubDiscussionNotFound       Code = "github_discussion_not_found"
	GitHubFailed                   Code = "github_failed"
	GitHubForbidden                Code = "github_forbidden"
	GitHubNotFound                 Code = "github_not_found"
	GitHubPageLimit                Code = "github_page_limit"
	GitHubQualifierScoped          Code = "github_qualifier_scoped"
	GitHubQualifierUnsupported     Code = "github_qualifier_unsupported"
	GitHubRateLimited              Code = "github_rate_limited"
	GitHubRequestInvalid           Code = "github_request_invalid"
	GitHubResponseInvalid          Code = "github_response_invalid"
	GitHubStatus                   Code = "github_status"
	GitHubTimeout                  Code = "github_timeout"
	GitHubUnauthorized             Code = "github_unauthorized"
	ImportModeInvalid              Code = "import_mode_invalid"
	ImportRolledBack               Code = "import_rolled_back"
	ImportSchemaUnsupported        Code = "import_schema_unsupported"
	InvalidCredentials             Code = "invalid_credentials"
	InvalidPassword                Code = "invalid_password"
	InvalidRequestBody             Code = "invalid_request_body"
	InvalidSetupCode               Code = "invalid_setup_code"
	InvalidUsername                Code = "invalid_username"
	KeepAliveRequired              Code = "keep_alive_required"
	KimiCodeAPIKeyOnly             Code = "kimi_code_api_key_only"
	LastAdmin                      Code = "last_admin"
	LimitInvalid                   Code = "limit_invalid"
	LimitTooLarge                  Code = "limit_too_large"
	MaintenanceConflict            Code = "maintenance_conflict"
	MaintenanceUnavailable         Code = "maintenance_unavailable"
	ModelBindingInvalid            Code = "model_binding_invalid"
	ModelCatalogUnavailable        Code = "model_catalog_unavailable"
	ModelConfigurationFailed       Code = "model_configuration_failed"
	ModelConfigurationNotFound     Code = "model_configuration_not_found"
	ModelConfigRequestInvalid      Code = "model_configuration_request_invalid"
	ModelConnectionFailed          Code = "model_connection_failed"
	ModelConnectionNotFound        Code = "model_connection_not_found"
	ModelConnectionRequestInvalid  Code = "model_connection_request_invalid"
	ModelDiscoveryFailed           Code = "model_discovery_failed"
	ModelDisplayNameTooLong        Code = "model_display_name_too_long"
	ModelNotInConfiguration        Code = "model_not_in_configuration"
	ModelSwitchFailed              Code = "model_switch_failed"
	ModelUnavailable               Code = "model_unavailable"
	NameRequired                   Code = "name_required"
	NameTaken                      Code = "name_taken"
	NameTooLong                    Code = "name_too_long"
	Nonce                          Code = "nonce"
	NotificationSessionRequired    Code = "notification_session_required"
	NotificationsUnavailable       Code = "notifications_unavailable"
	OnboardingAgentNameDuplicate   Code = "onboarding_agent_name_duplicate"
	OnboardingAgentNameFixed       Code = "onboarding_agent_name_fixed"
	OnboardingModelRequired        Code = "onboarding_model_required"
	OnboardingTemplateDuplicate    Code = "onboarding_template_duplicate"
	OnboardingTemplateRequired     Code = "onboarding_template_required"
	OnboardingTemplateUnknown      Code = "onboarding_template_unknown"
	OnboardingUnavailable          Code = "onboarding_unavailable"
	OpenCodeCatalogUnavailable     Code = "opencode_catalog_unavailable"
	PageInvalid                    Code = "page_invalid"
	PageSizeInvalid                Code = "page_size_invalid"
	PageSizeTooLarge               Code = "page_size_too_large"
	PausePending                   Code = "pause_pending"
	PreviewFeedbackUnavailable     Code = "preview_feedback_unavailable"
	RepositoryInUse                Code = "repository_in_use"
	RepositoryNotFound             Code = "repository_not_found"
	ProviderRequired               Code = "provider_required"
	QueueFull                      Code = "queue_full"
	QueueItemActive                Code = "queue_item_active"
	QueueItemCannotRemove          Code = "queue_item_cannot_remove"
	QueueItemIDRequired            Code = "queue_item_id_required"
	QueueOrderDuplicate            Code = "queue_order_duplicate"
	QueueOrderIncomplete           Code = "queue_order_incomplete"
	QueueOrderRequired             Code = "queue_order_required"
	RateLimited                    Code = "rate_limited"
	ReasoningEffortUnavailable     Code = "reasoning_effort_unavailable"
	ReferenceArtifactNotFound      Code = "reference_artifact_not_found"
	ReferenceGitHubInvalid         Code = "reference_github_invalid"
	ReferenceKindInvalid           Code = "reference_kind_invalid"
	ReferenceLaneInvalid           Code = "reference_lane_invalid"
	ReferenceLimit                 Code = "reference_limit"
	ReferenceRevisionInvalid       Code = "reference_revision_invalid"
	ReferenceRevisionNotFound      Code = "reference_revision_not_found"
	ReferenceScopeUnavailable      Code = "reference_scope_unavailable"
	ReferenceSessionNotFound       Code = "reference_session_not_found"
	RepoDirConflict                Code = "repo_dir_conflict"
	RepoDirInvalid                 Code = "repo_dir_invalid"
	RepoURLInvalid                 Code = "repo_url_invalid"
	RequestConflict                Code = "request_conflict"
	RequestFailed                  Code = "request_failed"
	RequestInvalid                 Code = "request_invalid"
	ResourceNotFound               Code = "resource_not_found"
	ResumeOptionsInvalid           Code = "resume_options_invalid"
	SandboxBridgeNotReady          Code = "sandbox_bridge_not_ready"
	SandboxBusy                    Code = "sandbox_busy"
	SandboxCapacityUnavailable     Code = "sandbox_capacity_unavailable"
	SandboxDestroyBusy             Code = "sandbox_destroy_busy"
	SandboxIDInvalid               Code = "sandbox_id_invalid"
	SandboxIDRequired              Code = "sandbox_id_required"
	SandboxLimit                   Code = "sandbox_limit"
	SandboxLogUnavailable          Code = "sandbox_log_unavailable"
	SandboxNotFound                Code = "sandbox_not_found"
	SandboxNotReady                Code = "sandbox_not_ready"
	SandboxNotRunning              Code = "sandbox_not_running"
	SandboxRecoveryFailed          Code = "sandbox_recovery_failed"
	SandboxServiceUnavailable      Code = "sandbox_service_unavailable"
	SecretEnvKey                   Code = "secret_env_key"
	SecretPlaceholderNewKey        Code = "secret_placeholder_new_key"
	SecretPlaceholderPublicValue   Code = "secret_placeholder_public_value"
	SecretsKeyMissing              Code = "secrets_key_missing"
	SelfReference                  Code = "self_reference"
	ServerHalting                  Code = "server_halting"
	ServiceTierUnavailable         Code = "service_tier_unavailable"
	SessionActive                  Code = "session_active"
	SessionBusy                    Code = "session_busy"
	SessionClosed                  Code = "session_closed"
	SessionCloseRequired           Code = "session_close_required"
	SessionError                   Code = "session_error"
	SessionNotFound                Code = "session_not_found"
	SessionNotRunning              Code = "session_not_running"
	SessionNotStopped              Code = "session_not_stopped"
	SessionRecovering              Code = "session_recovering"
	SessionStopped                 Code = "session_stopped"
	SettingAboveMax                Code = "setting_above_max"
	SettingBelowMin                Code = "setting_below_min"
	SettingMemoryTooSmall          Code = "setting_memory_too_small"
	SetupComplete                  Code = "setup_complete"
	SharedAgentUnavailable         Code = "shared_agent_unavailable"
	SkillNotFound                  Code = "skill_not_found"
	SkillRequired                  Code = "skill_required"
	SoloQueueFull                  Code = "solo_queue_full"
	SoloUnavailable                Code = "solo_unavailable"
	SSHKeyExists                   Code = "ssh_key_exists"
	SSHKeyIDInvalid                Code = "ssh_key_id_invalid"
	SSHKeyInvalid                  Code = "ssh_key_invalid"
	SSHKeyLimit                    Code = "ssh_key_limit"
	SSHKeyNotFound                 Code = "ssh_key_not_found"
	SSHKeyRSATooShort              Code = "ssh_key_rsa_too_short"
	SSHKeysUnavailable             Code = "ssh_keys_unavailable"
	SSHKeyTypeUnsupported          Code = "ssh_key_type_unsupported"
	StatsRangeInvalid              Code = "stats_range_invalid"
	StatsTimezoneInvalid           Code = "stats_timezone_invalid"
	StatsWindowInvalid             Code = "stats_window_invalid"
	TeamSetupInvalid               Code = "team_setup_invalid"
	TeamSetupNotFound              Code = "team_setup_not_found"
	TeamUnavailable                Code = "team_unavailable"
	TitleRequired                  Code = "title_required"
	TokenPricingInvalid            Code = "token_pricing_invalid"
	TokenStatsTimeout              Code = "token_stats_timeout"
	TurnChanged                    Code = "turn_changed"
	TurnNotFound                   Code = "turn_not_found"
	UploadFileRequired             Code = "upload_file_required"
	UpstreamUnavailable            Code = "upstream_unavailable"
	UTCOffsetInvalid               Code = "utc_offset_invalid"
	VCSFailed                      Code = "vcs_failed"
	VCSRevisionNotFound            Code = "vcs_revision_not_found"
	WakeFailed                     Code = "wake_failed"
	WorkspaceChangeNotFound        Code = "workspace_change_not_found"
	WorkspaceChangesUnavailable    Code = "workspace_changes_unavailable"
	WorkspaceFileTooLarge          Code = "workspace_file_too_large"
	WorkspaceMissing               Code = "workspace_missing"
	WorkspaceNameRequired          Code = "workspace_name_required"
	WorkspaceUnavailable           Code = "workspace_unavailable"
	ZIPInvalid                     Code = "zip_invalid"
	ZIPPathInvalid                 Code = "zip_path_invalid"
	ZIPReadFailed                  Code = "zip_read_failed"
)

var codes = []Code{
	AccessDenied,
	AccountExists,
	AccountNotFound,
	AdminRequired,
	AgentBackendInvalid,
	AgentInvalid,
	AgentJSONDuplicate,
	AgentJSONInvalid,
	AgentJSONMissing,
	AgentLanguageInvalid,
	AgentModelConfigurationInvalid,
	AgentNameInvalid,
	AgentNameTaken,
	AgentNoBackend,
	AgentNotFound,
	AgentProtected,
	AgentServiceUnavailable,
	AgentTargetNameRequired,
	AgentToolUngrantable,
	AgentZIPBudgetExceeded,
	AliasTaken,
	APIServiceUnavailable,
	ArtifactFileUnavailable,
	ArtifactNotFound,
	ArtifactPackUnavailable,
	ArtifactRecordNotFound,
	ArtifactRevisionInvalid,
	ArtifactServiceUnavailable,
	ArtifactVersionNotFound,
	AttachmentNotFound,
	AuditExportFailed,
	AuditFormatInvalid,
	AuditFromInvalid,
	AuditToInvalid,
	AuditUnavailable,
	AuditViewDenied,
	AuthenticationRequired,
	AuthUnavailable,
	BackupUnavailable,
	BlobIDInvalid,
	BlobReadFailed,
	BlobStoreUnavailable,
	BodyTooLarge,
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
	ClientMessageIDInvalid,
	CodexDeviceInvalidTarget,
	CodexDeviceLoginDisabled,
	CodexDeviceNotEnabled,
	CodexLoginFileAPIKey,
	CodexLoginFileEmpty,
	CodexLoginFileInvalid,
	CodexLoginFileNoRefreshToken,
	CodexSignInUpstreamFailed,
	CommandContextShared,
	CommandHasAttachments,
	CommitEmailInvalid,
	CommitNameInvalid,
	ConfigurationNotBound,
	ConfigurationUnavailable,
	ContentRequired,
	CredentialEnvKeyInvalid,
	CredentialHostInvalid,
	CredentialHostMismatch,
	CredentialInvalid,
	CredentialKnownHostsInvalid,
	CredentialMissing,
	CredentialNameRequired,
	CredentialNotFound,
	CredentialProtocolMismatch,
	CredentialPurposeInvalid,
	CredentialTargetRequired,
	CredentialTokenInvalid,
	CredentialTypeRequired,
	CredentialUnavailable,
	CrossOriginSessionRequest,
	CSRF,
	CurrentPasswordIncorrect,
	DashboardUnavailable,
	DesktopControlUnavailable,
	DesktopHolderInvalid,
	DesktopPreviewUnavailable,
	DesktopStatusUnavailable,
	DeviceLoginSessionNotFound,
	DirectPreviewUnavailable,
	DoctorSessionNotFound,
	EmbedSessionFailed,
	EmbedSessionInvalid,
	EmbedTicketFailed,
	EmbedTicketInvalid,
	EmbedUnavailable,
	FeedbackContentRequired,
	GitHubDeviceInvalidTarget,
	GitHubDeviceLoginDisabled,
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
	ImportModeInvalid,
	ImportRolledBack,
	ImportSchemaUnsupported,
	InvalidCredentials,
	InvalidPassword,
	InvalidRequestBody,
	InvalidSetupCode,
	InvalidUsername,
	KeepAliveRequired,
	KimiCodeAPIKeyOnly,
	LastAdmin,
	LimitInvalid,
	LimitTooLarge,
	MaintenanceConflict,
	MaintenanceUnavailable,
	ModelBindingInvalid,
	ModelCatalogUnavailable,
	ModelConfigurationFailed,
	ModelConfigurationNotFound,
	ModelConfigRequestInvalid,
	ModelConnectionFailed,
	ModelConnectionNotFound,
	ModelConnectionRequestInvalid,
	ModelDiscoveryFailed,
	ModelDisplayNameTooLong,
	ModelNotInConfiguration,
	ModelSwitchFailed,
	ModelUnavailable,
	NameRequired,
	NameTaken,
	NameTooLong,
	Nonce,
	NotificationSessionRequired,
	NotificationsUnavailable,
	OnboardingAgentNameDuplicate,
	OnboardingAgentNameFixed,
	OnboardingModelRequired,
	OnboardingTemplateDuplicate,
	OnboardingTemplateRequired,
	OnboardingTemplateUnknown,
	OnboardingUnavailable,
	OpenCodeCatalogUnavailable,
	PageInvalid,
	PageSizeInvalid,
	PageSizeTooLarge,
	PausePending,
	PreviewFeedbackUnavailable,
	RepositoryInUse,
	RepositoryNotFound,
	ProviderRequired,
	QueueFull,
	QueueItemActive,
	QueueItemCannotRemove,
	QueueItemIDRequired,
	QueueOrderDuplicate,
	QueueOrderIncomplete,
	QueueOrderRequired,
	RateLimited,
	ReasoningEffortUnavailable,
	ReferenceArtifactNotFound,
	ReferenceGitHubInvalid,
	ReferenceKindInvalid,
	ReferenceLaneInvalid,
	ReferenceLimit,
	ReferenceRevisionInvalid,
	ReferenceRevisionNotFound,
	ReferenceScopeUnavailable,
	ReferenceSessionNotFound,
	RepoDirConflict,
	RepoDirInvalid,
	RepoURLInvalid,
	RequestConflict,
	RequestFailed,
	RequestInvalid,
	ResourceNotFound,
	ResumeOptionsInvalid,
	SandboxBridgeNotReady,
	SandboxBusy,
	SandboxCapacityUnavailable,
	SandboxDestroyBusy,
	SandboxIDInvalid,
	SandboxIDRequired,
	SandboxLimit,
	SandboxLogUnavailable,
	SandboxNotFound,
	SandboxNotReady,
	SandboxNotRunning,
	SandboxRecoveryFailed,
	SandboxServiceUnavailable,
	SecretEnvKey,
	SecretPlaceholderNewKey,
	SecretPlaceholderPublicValue,
	SecretsKeyMissing,
	SelfReference,
	ServerHalting,
	ServiceTierUnavailable,
	SessionActive,
	SessionBusy,
	SessionClosed,
	SessionCloseRequired,
	SessionError,
	SessionNotFound,
	SessionNotRunning,
	SessionNotStopped,
	SessionRecovering,
	SessionStopped,
	SettingAboveMax,
	SettingBelowMin,
	SettingMemoryTooSmall,
	SetupComplete,
	SharedAgentUnavailable,
	SkillNotFound,
	SkillRequired,
	SoloQueueFull,
	SoloUnavailable,
	SSHKeyExists,
	SSHKeyIDInvalid,
	SSHKeyInvalid,
	SSHKeyLimit,
	SSHKeyNotFound,
	SSHKeyRSATooShort,
	SSHKeysUnavailable,
	SSHKeyTypeUnsupported,
	StatsRangeInvalid,
	StatsTimezoneInvalid,
	StatsWindowInvalid,
	TeamSetupInvalid,
	TeamSetupNotFound,
	TeamUnavailable,
	TitleRequired,
	TokenPricingInvalid,
	TokenStatsTimeout,
	TurnChanged,
	TurnNotFound,
	UploadFileRequired,
	UpstreamUnavailable,
	UTCOffsetInvalid,
	VCSFailed,
	VCSRevisionNotFound,
	WakeFailed,
	WorkspaceChangeNotFound,
	WorkspaceChangesUnavailable,
	WorkspaceFileTooLarge,
	WorkspaceMissing,
	WorkspaceNameRequired,
	WorkspaceUnavailable,
	ZIPInvalid,
	ZIPPathInvalid,
	ZIPReadFailed,
}

// Codes returns the stable codes that must have translations.
func Codes() []string {
	values := make([]string, len(codes))
	for i, code := range codes {
		values[i] = string(code)
	}
	return values
}

// Registered reports whether code belongs to the browser error catalog.
func Registered(code Code) bool { return slices.Contains(codes, code) }
