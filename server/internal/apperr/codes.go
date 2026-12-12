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
	AgentNoCapabilities            Code = "agent_no_capabilities"
	AgentNotFound                  Code = "agent_not_found"
	AgentProtected                 Code = "agent_protected"
	AgentRenameRollbackFailed      Code = "agent_rename_rollback_failed"
	AgentServiceUnavailable        Code = "agent_service_unavailable"
	AgentTargetNameRequired        Code = "agent_target_name_required"
	AgentZIPBudgetExceeded         Code = "agent_zip_budget_exceeded"
	AliasTaken                     Code = "alias_taken"
	AlreadyDone                    Code = "already_done"
	AnnotationFieldRequired        Code = "annotation_field_required"
	AnnotationScreenshotInvalid    Code = "annotation_screenshot_invalid"
	AnnotationSeqDuplicate         Code = "annotation_seq_duplicate"
	AnnotationSeqInvalid           Code = "annotation_seq_invalid"
	APIKeyNotFound                 Code = "api_key_not_found"
	APIKeyRequired                 Code = "api_key_required"
	APIServiceUnavailable          Code = "api_service_unavailable"
	ArtifactConflict               Code = "artifact_conflict"
	ArtifactDeleteRunActive        Code = "artifact_delete_run_active"
	ArtifactFileUnavailable        Code = "artifact_file_unavailable"
	ArtifactFilterConflict         Code = "artifact_filter_conflict"
	ArtifactInvalid                Code = "artifact_invalid"
	ArtifactNameInvalid            Code = "artifact_name_invalid"
	ArtifactNotFound               Code = "artifact_not_found"
	ArtifactPackUnavailable        Code = "artifact_pack_unavailable"
	ArtifactReadonly               Code = "artifact_readonly"
	ArtifactRecordNotFound         Code = "artifact_record_not_found"
	ArtifactRevisionInvalid        Code = "artifact_revision_invalid"
	ArtifactRunEnded               Code = "artifact_run_ended"
	ArtifactRunRunning             Code = "artifact_run_running"
	ArtifactServiceUnavailable     Code = "artifact_service_unavailable"
	ArtifactSessionBusy            Code = "artifact_session_busy"
	ArtifactVersionNotFound        Code = "artifact_version_not_found"
	AttachmentNotFound             Code = "attachment_not_found"
	AuditExportFailed              Code = "audit_export_failed"
	AuditFormatInvalid             Code = "audit_format_invalid"
	AuditFromInvalid               Code = "audit_from_invalid"
	AuditRequired                  Code = "audit_required"
	AuditToInvalid                 Code = "audit_to_invalid"
	AuditUnavailable               Code = "audit_unavailable"
	AuditViewDenied                Code = "audit_view_denied"
	AuthenticationRequired         Code = "authentication_required"
	AuthUnavailable                Code = "auth_unavailable"
	BackupUnavailable              Code = "backup_unavailable"
	BaselineWorkflowUnavailable    Code = "baseline_workflow_unavailable"
	BindingsStaleModel             Code = "bindings_stale_model"
	BindingsStaleRepo              Code = "bindings_stale_repo"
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
	ChoiceAlreadySubmitted         Code = "choice_already_submitted"
	ClarifyPending                 Code = "clarify_pending"
	ClarifyQueueFull               Code = "clarify_queue_full"
	ClarifyVisitEnded              Code = "clarify_visit_ended"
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
	ConfirmIncomplete              Code = "confirm_incomplete"
	ConfirmTurnTimeout             Code = "confirm_turn_timeout"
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
	DialogueNotFound               Code = "dialogue_not_found"
	DirectPreviewUnavailable       Code = "direct_preview_unavailable"
	DoctorSessionNotFound          Code = "doctor_session_not_found"
	EmbedSessionFailed             Code = "embed_session_failed"
	EmbedSessionInvalid            Code = "embed_session_invalid"
	EmbedTicketFailed              Code = "embed_ticket_failed"
	EmbedTicketInvalid             Code = "embed_ticket_invalid"
	EmbedUnavailable               Code = "embed_unavailable"
	EmptyReply                     Code = "empty_reply"
	FeedbackContentRequired        Code = "feedback_content_required"
	GateActionInvalid              Code = "gate_action_invalid"
	GateAlreadyResolved            Code = "gate_already_resolved"
	GateArtifactNotPrimary         Code = "gate_artifact_not_primary"
	GateFormRequired               Code = "gate_form_required"
	GateNotPending                 Code = "gate_not_pending"
	GateRunNotWaiting              Code = "gate_run_not_waiting"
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
	GraphCapsClarifyNeedsTool      Code = "graph_caps_clarify_needs_tool"
	GraphCapsClarifyReview         Code = "graph_caps_clarify_review"
	GraphCapsInteractionInvalid    Code = "graph_caps_interaction_invalid"
	GraphCapsInvalid               Code = "graph_caps_invalid"
	GraphCapsMissing               Code = "graph_caps_missing"
	GraphCapsRoundsNegative        Code = "graph_caps_rounds_negative"
	GraphCapsSchemaDuplicate       Code = "graph_caps_schema_duplicate"
	GraphCapsSchemaUnknown         Code = "graph_caps_schema_unknown"
	GraphCapsToolUngrantable       Code = "graph_caps_tool_ungrantable"
	GraphEdgeDangling              Code = "graph_edge_dangling"
	GraphEdgeUnsupported           Code = "graph_edge_unsupported"
	GraphEmpty                     Code = "graph_empty"
	GraphFanoutAmbiguous           Code = "graph_fanout_ambiguous"
	GraphInputHasIncoming          Code = "graph_input_has_incoming"
	GraphInputMissing              Code = "graph_input_missing"
	GraphInputMultiple             Code = "graph_input_multiple"
	GraphNudgeInvalid              Code = "graph_nudge_invalid"
	GraphOutputHasOutgoing         Code = "graph_output_has_outgoing"
	GraphOutputMissing             Code = "graph_output_missing"
	GraphRollbackLimitInvalid      Code = "graph_rollback_limit_invalid"
	GraphTimeoutInvalid            Code = "graph_timeout_invalid"
	GraphUnknownNodeType           Code = "graph_unknown_node_type"
	ImageIndexInvalid              Code = "image_index_invalid"
	ImageNotFound                  Code = "image_not_found"
	ImportEdgeDangling             Code = "import_edge_dangling"
	ImportFieldMissing             Code = "import_field_missing"
	ImportJSONInvalid              Code = "import_json_invalid"
	ImportModeInvalid              Code = "import_mode_invalid"
	ImportRolledBack               Code = "import_rolled_back"
	ImportSchemaUnsupported        Code = "import_schema_unsupported"
	InvalidCredentials             Code = "invalid_credentials"
	InvalidPassword                Code = "invalid_password"
	InvalidPermissionPreset        Code = "invalid_permission_preset"
	InvalidRequestBody             Code = "invalid_request_body"
	InvalidSetupCode               Code = "invalid_setup_code"
	InvalidTTL                     Code = "invalid_ttl"
	InvalidUsername                Code = "invalid_username"
	IterationInvalid               Code = "iteration_invalid"
	IterationRequiresUntil         Code = "iteration_requires_until"
	KeepAliveRequired              Code = "keep_alive_required"
	KimiCodeAPIKeyOnly             Code = "kimi_code_api_key_only"
	LastAdmin                      Code = "last_admin"
	LaunchModelNotClarify          Code = "launch_model_not_clarify"
	LaunchModelUnverifiable        Code = "launch_model_unverifiable"
	LimitInvalid                   Code = "limit_invalid"
	LimitTooLarge                  Code = "limit_too_large"
	LiveAcceptingWait              Code = "live_accepting_wait"
	LiveAcceptRetryOnly            Code = "live_accept_retry_only"
	LiveAcceptVariantRequired      Code = "live_accept_variant_required"
	LiveActionUnknown              Code = "live_action_unknown"
	LiveAdjustmentRequired         Code = "live_adjustment_required"
	LiveBusy                       Code = "live_busy"
	LiveCandidatesCountInvalid     Code = "live_candidates_count_invalid"
	LiveCandidatesCountMismatch    Code = "live_candidates_count_mismatch"
	LiveCandidatesFailed           Code = "live_candidates_failed"
	LiveCandidatesTooFew           Code = "live_candidates_too_few"
	LiveChangeRequired             Code = "live_change_required"
	LiveCurrentVariantMissing      Code = "live_current_variant_missing"
	LiveDisabled                   Code = "live_disabled"
	LiveDiscardingWait             Code = "live_discarding_wait"
	LiveDuplicate                  Code = "live_duplicate"
	LiveEffectRequired             Code = "live_effect_required"
	LiveElementRequired            Code = "live_element_required"
	LiveEventLogUnavailable        Code = "live_event_log_unavailable"
	LiveExtraVariantRange          Code = "live_extra_variant_range"
	LiveMarkKindUnknown            Code = "live_mark_kind_unknown"
	LiveMarkPointRange             Code = "live_mark_point_range"
	LiveMarkPointRequired          Code = "live_mark_point_required"
	LiveMarkPointsInvalid          Code = "live_mark_points_invalid"
	LiveMarksOpsOnly               Code = "live_marks_ops_only"
	LiveMarksTooMany               Code = "live_marks_too_many"
	LiveMarkTargetSelector         Code = "live_mark_target_selector"
	LiveMarkTargetsTooMany         Code = "live_mark_targets_too_many"
	LiveOpen                       Code = "live_open"
	LiveOpenSession                Code = "live_open_session"
	LiveOpUnknown                  Code = "live_op_unknown"
	LivePagePromptRequired         Code = "live_page_prompt_required"
	LivePagePromptTooLong          Code = "live_page_prompt_too_long"
	LivePageScopeGenerateOnly      Code = "live_page_scope_generate_only"
	LiveParamNameInvalid           Code = "live_param_name_invalid"
	LiveParamNumberInvalid         Code = "live_param_number_invalid"
	LiveParamsTooMany              Code = "live_params_too_many"
	LiveParamValueTooLong          Code = "live_param_value_too_long"
	LiveParamValueType             Code = "live_param_value_type"
	LivePositionInvalid            Code = "live_position_invalid"
	LiveReadyNeedsVariants         Code = "live_ready_needs_variants"
	LiveRefineVariantRequired      Code = "live_refine_variant_required"
	LiveReportCandidatesReady      Code = "live_report_candidates_ready"
	LiveReportNeedsContext         Code = "live_report_needs_context"
	LiveReportNoSession            Code = "live_report_no_session"
	LiveReportNotAllowed           Code = "live_report_not_allowed"
	LiveReportOtherAccepting       Code = "live_report_other_accepting"
	LiveReportSidInvalid           Code = "live_report_sid_invalid"
	LiveReportStateInvalid         Code = "live_report_state_invalid"
	LiveReportStateTransition      Code = "live_report_state_transition"
	LiveReportSwitchFirst          Code = "live_report_switch_first"
	LiveRetryUnsupported           Code = "live_retry_unsupported"
	LiveScanFailed                 Code = "live_scan_failed"
	LiveSessionEnded               Code = "live_session_ended"
	LiveSessionMissing             Code = "live_session_missing"
	LiveSessionStarted             Code = "live_session_started"
	LiveSidInvalid                 Code = "live_sid_invalid"
	LiveSidTaken                   Code = "live_sid_taken"
	LiveSteerReuse                 Code = "live_steer_reuse"
	LiveUnavailable                Code = "live_unavailable"
	LiveUnsupported                Code = "live_unsupported"
	LiveVariantCountRange          Code = "live_variant_count_range"
	LiveVariantMissing             Code = "live_variant_missing"
	LiveVariantNumberDuplicate     Code = "live_variant_number_duplicate"
	LiveVariantNumberInvalid       Code = "live_variant_number_invalid"
	LiveVariantsGenerating         Code = "live_variants_generating"
	LiveVariantsNotReady           Code = "live_variants_not_ready"
	LiveVariantsTooMany            Code = "live_variants_too_many"
	MainChatPrivate                Code = "main_chat_private"
	MainChatUnavailable            Code = "main_chat_unavailable"
	MaintenanceConflict            Code = "maintenance_conflict"
	MaintenanceUnavailable         Code = "maintenance_unavailable"
	ModelBindingInvalid            Code = "model_binding_invalid"
	ModelCatalogUnavailable        Code = "model_catalog_unavailable"
	ModelChoiceUnavailable         Code = "model_choice_unavailable"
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
	NodeAgentDeleted               Code = "node_agent_deleted"
	NodeAgentMissing               Code = "node_agent_missing"
	NodeAgentUnset                 Code = "node_agent_unset"
	NodeFinishing                  Code = "node_finishing"
	NodeIterationRequired          Code = "node_iteration_required"
	NodeNotCurrent                 Code = "node_not_current"
	NodeNotFound                   Code = "node_not_found"
	NodePreviewChatUnsupported     Code = "node_preview_chat_unsupported"
	Nonce                          Code = "nonce"
	NoStandardAction               Code = "no_standard_action"
	NotAutoNode                    Code = "not_auto_node"
	NotHumanGate                   Code = "not_human_gate"
	NotificationRunRequired        Code = "notification_run_required"
	NotificationsUnavailable       Code = "notifications_unavailable"
	NotReviewSession               Code = "not_review_session"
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
	PortNotRegistered              Code = "port_not_registered"
	PreviewChatServiceUnavailable  Code = "preview_chat_service_unavailable"
	PreviewExpired                 Code = "preview_expired"
	PreviewFeedbackUnavailable     Code = "preview_feedback_unavailable"
	PreviewMessageInvalid          Code = "preview_message_invalid"
	PreviewMessageNotQueued        Code = "preview_message_not_queued"
	PreviewNotRegistered           Code = "preview_not_registered"
	PreviewReferenceKindInvalid    Code = "preview_reference_kind_invalid"
	PreviewReferencePrivate        Code = "preview_reference_private"
	PreviewSandboxGone             Code = "preview_sandbox_gone"
	PreviewShareCreateFailed       Code = "preview_share_create_failed"
	PreviewShareRevokeFailed       Code = "preview_share_revoke_failed"
	PreviewTicketFailed            Code = "preview_ticket_failed"
	PreviewTicketInvalid           Code = "preview_ticket_invalid"
	PreviewTicketUnavailable       Code = "preview_ticket_unavailable"
	PreviewTurnInvalid             Code = "preview_turn_invalid"
	PreviewUnavailable             Code = "preview_unavailable"
	ProjectNotFound                Code = "project_not_found"
	ProviderRequired               Code = "provider_required"
	QueueFull                      Code = "queue_full"
	QueueItemActive                Code = "queue_item_active"
	QueueItemCannotRemove          Code = "queue_item_cannot_remove"
	QueueItemIDRequired            Code = "queue_item_id_required"
	QueueOrderDuplicate            Code = "queue_order_duplicate"
	QueueOrderIncomplete           Code = "queue_order_incomplete"
	QueueOrderRequired             Code = "queue_order_required"
	RateLimited                    Code = "rate_limited"
	ReactFailed                    Code = "react_failed"
	ReactReviewUnsupported         Code = "react_review_unsupported"
	ReasoningEffortUnavailable     Code = "reasoning_effort_unavailable"
	ReferenceArtifactNotFound      Code = "reference_artifact_not_found"
	ReferenceGitHubInvalid         Code = "reference_github_invalid"
	ReferenceKindInvalid           Code = "reference_kind_invalid"
	ReferenceLaneInvalid           Code = "reference_lane_invalid"
	ReferenceLimit                 Code = "reference_limit"
	ReferenceNotSupported          Code = "reference_not_supported"
	ReferenceRevisionInvalid       Code = "reference_revision_invalid"
	ReferenceRevisionNotFound      Code = "reference_revision_not_found"
	ReferenceScopeUnavailable      Code = "reference_scope_unavailable"
	ReferenceSessionNotFound       Code = "reference_session_not_found"
	ReplyContentRequired           Code = "reply_content_required"
	RepoDirConflict                Code = "repo_dir_conflict"
	RepoDirInvalid                 Code = "repo_dir_invalid"
	RepoURLInvalid                 Code = "repo_url_invalid"
	RequestConflict                Code = "request_conflict"
	RequestFailed                  Code = "request_failed"
	RequestInvalid                 Code = "request_invalid"
	ResourceNotFound               Code = "resource_not_found"
	ResumeAdmissionFailed          Code = "resume_admission_failed"
	ResumeNodeMissing              Code = "resume_node_missing"
	ResumeNoHistory                Code = "resume_no_history"
	ResumeNoNode                   Code = "resume_no_node"
	ResumeOptionsInvalid           Code = "resume_options_invalid"
	ResumeStatusInvalid            Code = "resume_status_invalid"
	RetryDialogueUnsupported       Code = "retry_dialogue_unsupported"
	RetryForceConflict             Code = "retry_force_conflict"
	RetryNothing                   Code = "retry_nothing"
	ReviewBusy                     Code = "review_busy"
	ReviewConversationMissing      Code = "review_conversation_missing"
	ReviewNotPending               Code = "review_not_pending"
	ReviewPending                  Code = "review_pending"
	ReviewProducerMissing          Code = "review_producer_missing"
	ReviewProducerUnknown          Code = "review_producer_unknown"
	ReviewQueueFull                Code = "review_queue_full"
	ReviewSessionEnded             Code = "review_session_ended"
	ReviewSessionUnavailable       Code = "review_session_unavailable"
	ReviewShareRequired            Code = "review_share_required"
	ReviewValidationFailed         Code = "review_validation_failed"
	RunDeleteActive                Code = "run_delete_active"
	RunEnded                       Code = "run_ended"
	RunExecuting                   Code = "run_executing"
	RunInputRequired               Code = "run_input_required"
	RunNotFound                    Code = "run_not_found"
	RunNotRunning                  Code = "run_not_running"
	RunPriorityInvalid             Code = "run_priority_invalid"
	RunReadFailed                  Code = "run_read_failed"
	RunRepoDeleted                 Code = "run_repo_deleted"
	RunRepoUnbound                 Code = "run_repo_unbound"
	RunTagInvalid                  Code = "run_tag_invalid"
	RunTagsUnavailable             Code = "run_tags_unavailable"
	RunTriggerInvalid              Code = "run_trigger_invalid"
	SandboxAbortFailed             Code = "sandbox_abort_failed"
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
	SandboxSwitching               Code = "sandbox_switching"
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
	SessionCold                    Code = "session_cold"
	SessionColdCancel              Code = "session_cold_cancel"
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
	ShareCancelDenied              Code = "share_cancel_denied"
	ShareChatUnsupported           Code = "share_chat_unsupported"
	ShareCommentTooLong            Code = "share_comment_too_long"
	SharedAgentUnavailable         Code = "shared_agent_unavailable"
	ShareDecisionConflict          Code = "share_decision_conflict"
	ShareDecisionDenied            Code = "share_decision_denied"
	ShareDecisionFailed            Code = "share_decision_failed"
	ShareFailed                    Code = "share_failed"
	ShareLinkInactive              Code = "share_link_inactive"
	ShareLiveDenied                Code = "share_live_denied"
	ShareNonceFailed               Code = "share_nonce_failed"
	ShareNotActive                 Code = "share_not_active"
	ShareNotFound                  Code = "share_not_found"
	SharePermissionDenied          Code = "share_permission_denied"
	SharePreviewUnsupported        Code = "share_preview_unsupported"
	ShareProcessDenied             Code = "share_process_denied"
	ShareReferencesDenied          Code = "share_references_denied"
	ShareReplyDenied               Code = "share_reply_denied"
	ShareUnavailable               Code = "share_unavailable"
	ShareVisitorNameTooLong        Code = "share_visitor_name_too_long"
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
	TakeoverIterationInvalid       Code = "takeover_iteration_invalid"
	TeamSetupInvalid               Code = "team_setup_invalid"
	TeamSetupNotFound              Code = "team_setup_not_found"
	TeamUnavailable                Code = "team_unavailable"
	TitleRequired                  Code = "title_required"
	TokenPricingInvalid            Code = "token_pricing_invalid"
	TokenStatsTimeout              Code = "token_stats_timeout"
	TurnChanged                    Code = "turn_changed"
	TurnNotFound                   Code = "turn_not_found"
	UnsupportedAction              Code = "unsupported_action"
	UntilNotFound                  Code = "until_not_found"
	UploadFileRequired             Code = "upload_file_required"
	UpstreamUnavailable            Code = "upstream_unavailable"
	UsedReadonly                   Code = "used_readonly"
	UTCOffsetInvalid               Code = "utc_offset_invalid"
	VCSFailed                      Code = "vcs_failed"
	VCSRevisionNotFound            Code = "vcs_revision_not_found"
	VisitEnded                     Code = "visit_ended"
	VisitNotStarted                Code = "visit_not_started"
	VisitorRequired                Code = "visitor_required"
	VisitorsFull                   Code = "visitors_full"
	VisitorUnsupported             Code = "visitor_unsupported"
	WakeFailed                     Code = "wake_failed"
	WorkflowAgentsDeleted          Code = "workflow_agents_deleted"
	WorkflowLanguageInvalid        Code = "workflow_language_invalid"
	WorkflowNameExists             Code = "workflow_name_exists"
	WorkflowNameRequired           Code = "workflow_name_required"
	WorkflowNotFound               Code = "workflow_not_found"
	WorkflowNotPublished           Code = "workflow_not_published"
	WorkflowReferenceRenameFailed  Code = "workflow_reference_rename_failed"
	WorkflowRepoNotFound           Code = "workflow_repo_not_found"
	WorkflowVersionInvalid         Code = "workflow_version_invalid"
	WorkflowVersionNotFound        Code = "workflow_version_not_found"
	WorkflowVisibilityRequired     Code = "workflow_visibility_required"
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
	AgentNoCapabilities,
	AgentNotFound,
	AgentProtected,
	AgentRenameRollbackFailed,
	AgentServiceUnavailable,
	AgentTargetNameRequired,
	AgentZIPBudgetExceeded,
	AliasTaken,
	AlreadyDone,
	AnnotationFieldRequired,
	AnnotationScreenshotInvalid,
	AnnotationSeqDuplicate,
	AnnotationSeqInvalid,
	APIKeyNotFound,
	APIKeyRequired,
	APIServiceUnavailable,
	ArtifactConflict,
	ArtifactDeleteRunActive,
	ArtifactFileUnavailable,
	ArtifactFilterConflict,
	ArtifactInvalid,
	ArtifactNameInvalid,
	ArtifactNotFound,
	ArtifactPackUnavailable,
	ArtifactReadonly,
	ArtifactRecordNotFound,
	ArtifactRevisionInvalid,
	ArtifactRunEnded,
	ArtifactRunRunning,
	ArtifactServiceUnavailable,
	ArtifactSessionBusy,
	ArtifactVersionNotFound,
	AttachmentNotFound,
	AuditExportFailed,
	AuditFormatInvalid,
	AuditFromInvalid,
	AuditRequired,
	AuditToInvalid,
	AuditUnavailable,
	AuditViewDenied,
	AuthenticationRequired,
	AuthUnavailable,
	BackupUnavailable,
	BaselineWorkflowUnavailable,
	BindingsStaleModel,
	BindingsStaleRepo,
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
	ChoiceAlreadySubmitted,
	ClarifyPending,
	ClarifyQueueFull,
	ClarifyVisitEnded,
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
	ConfirmIncomplete,
	ConfirmTurnTimeout,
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
	DialogueNotFound,
	DirectPreviewUnavailable,
	DoctorSessionNotFound,
	EmbedSessionFailed,
	EmbedSessionInvalid,
	EmbedTicketFailed,
	EmbedTicketInvalid,
	EmbedUnavailable,
	EmptyReply,
	FeedbackContentRequired,
	GateActionInvalid,
	GateAlreadyResolved,
	GateArtifactNotPrimary,
	GateFormRequired,
	GateNotPending,
	GateRunNotWaiting,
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
	GraphCapsClarifyNeedsTool,
	GraphCapsClarifyReview,
	GraphCapsInteractionInvalid,
	GraphCapsInvalid,
	GraphCapsMissing,
	GraphCapsRoundsNegative,
	GraphCapsSchemaDuplicate,
	GraphCapsSchemaUnknown,
	GraphCapsToolUngrantable,
	GraphEdgeDangling,
	GraphEdgeUnsupported,
	GraphEmpty,
	GraphFanoutAmbiguous,
	GraphInputHasIncoming,
	GraphInputMissing,
	GraphInputMultiple,
	GraphNudgeInvalid,
	GraphOutputHasOutgoing,
	GraphOutputMissing,
	GraphRollbackLimitInvalid,
	GraphTimeoutInvalid,
	GraphUnknownNodeType,
	ImageIndexInvalid,
	ImageNotFound,
	ImportEdgeDangling,
	ImportFieldMissing,
	ImportJSONInvalid,
	ImportModeInvalid,
	ImportRolledBack,
	ImportSchemaUnsupported,
	InvalidCredentials,
	InvalidPassword,
	InvalidPermissionPreset,
	InvalidRequestBody,
	InvalidSetupCode,
	InvalidTTL,
	InvalidUsername,
	IterationInvalid,
	IterationRequiresUntil,
	KeepAliveRequired,
	KimiCodeAPIKeyOnly,
	LastAdmin,
	LaunchModelNotClarify,
	LaunchModelUnverifiable,
	LimitInvalid,
	LimitTooLarge,
	LiveAcceptingWait,
	LiveAcceptRetryOnly,
	LiveAcceptVariantRequired,
	LiveActionUnknown,
	LiveAdjustmentRequired,
	LiveBusy,
	LiveCandidatesCountInvalid,
	LiveCandidatesCountMismatch,
	LiveCandidatesFailed,
	LiveCandidatesTooFew,
	LiveChangeRequired,
	LiveCurrentVariantMissing,
	LiveDisabled,
	LiveDiscardingWait,
	LiveDuplicate,
	LiveEffectRequired,
	LiveElementRequired,
	LiveEventLogUnavailable,
	LiveExtraVariantRange,
	LiveMarkKindUnknown,
	LiveMarkPointRange,
	LiveMarkPointRequired,
	LiveMarkPointsInvalid,
	LiveMarksOpsOnly,
	LiveMarksTooMany,
	LiveMarkTargetSelector,
	LiveMarkTargetsTooMany,
	LiveOpen,
	LiveOpenSession,
	LiveOpUnknown,
	LivePagePromptRequired,
	LivePagePromptTooLong,
	LivePageScopeGenerateOnly,
	LiveParamNameInvalid,
	LiveParamNumberInvalid,
	LiveParamsTooMany,
	LiveParamValueTooLong,
	LiveParamValueType,
	LivePositionInvalid,
	LiveReadyNeedsVariants,
	LiveRefineVariantRequired,
	LiveReportCandidatesReady,
	LiveReportNeedsContext,
	LiveReportNoSession,
	LiveReportNotAllowed,
	LiveReportOtherAccepting,
	LiveReportSidInvalid,
	LiveReportStateInvalid,
	LiveReportStateTransition,
	LiveReportSwitchFirst,
	LiveRetryUnsupported,
	LiveScanFailed,
	LiveSessionEnded,
	LiveSessionMissing,
	LiveSessionStarted,
	LiveSidInvalid,
	LiveSidTaken,
	LiveSteerReuse,
	LiveUnavailable,
	LiveUnsupported,
	LiveVariantCountRange,
	LiveVariantMissing,
	LiveVariantNumberDuplicate,
	LiveVariantNumberInvalid,
	LiveVariantsGenerating,
	LiveVariantsNotReady,
	LiveVariantsTooMany,
	MainChatPrivate,
	MainChatUnavailable,
	MaintenanceConflict,
	MaintenanceUnavailable,
	ModelBindingInvalid,
	ModelCatalogUnavailable,
	ModelChoiceUnavailable,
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
	NodeAgentDeleted,
	NodeAgentMissing,
	NodeAgentUnset,
	NodeFinishing,
	NodeIterationRequired,
	NodeNotCurrent,
	NodeNotFound,
	NodePreviewChatUnsupported,
	Nonce,
	NoStandardAction,
	NotAutoNode,
	NotHumanGate,
	NotificationRunRequired,
	NotificationsUnavailable,
	NotReviewSession,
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
	PortNotRegistered,
	PreviewChatServiceUnavailable,
	PreviewExpired,
	PreviewFeedbackUnavailable,
	PreviewMessageInvalid,
	PreviewMessageNotQueued,
	PreviewNotRegistered,
	PreviewReferenceKindInvalid,
	PreviewReferencePrivate,
	PreviewSandboxGone,
	PreviewShareCreateFailed,
	PreviewShareRevokeFailed,
	PreviewTicketFailed,
	PreviewTicketInvalid,
	PreviewTicketUnavailable,
	PreviewTurnInvalid,
	PreviewUnavailable,
	ProjectNotFound,
	ProviderRequired,
	QueueFull,
	QueueItemActive,
	QueueItemCannotRemove,
	QueueItemIDRequired,
	QueueOrderDuplicate,
	QueueOrderIncomplete,
	QueueOrderRequired,
	RateLimited,
	ReactFailed,
	ReactReviewUnsupported,
	ReasoningEffortUnavailable,
	ReferenceArtifactNotFound,
	ReferenceGitHubInvalid,
	ReferenceKindInvalid,
	ReferenceLaneInvalid,
	ReferenceLimit,
	ReferenceNotSupported,
	ReferenceRevisionInvalid,
	ReferenceRevisionNotFound,
	ReferenceScopeUnavailable,
	ReferenceSessionNotFound,
	ReplyContentRequired,
	RepoDirConflict,
	RepoDirInvalid,
	RepoURLInvalid,
	RequestConflict,
	RequestFailed,
	RequestInvalid,
	ResourceNotFound,
	ResumeAdmissionFailed,
	ResumeNodeMissing,
	ResumeNoHistory,
	ResumeNoNode,
	ResumeOptionsInvalid,
	ResumeStatusInvalid,
	RetryDialogueUnsupported,
	RetryForceConflict,
	RetryNothing,
	ReviewBusy,
	ReviewConversationMissing,
	ReviewNotPending,
	ReviewPending,
	ReviewProducerMissing,
	ReviewProducerUnknown,
	ReviewQueueFull,
	ReviewSessionEnded,
	ReviewSessionUnavailable,
	ReviewShareRequired,
	ReviewValidationFailed,
	RunDeleteActive,
	RunEnded,
	RunExecuting,
	RunInputRequired,
	RunNotFound,
	RunNotRunning,
	RunPriorityInvalid,
	RunReadFailed,
	RunRepoDeleted,
	RunRepoUnbound,
	RunTagInvalid,
	RunTagsUnavailable,
	RunTriggerInvalid,
	SandboxAbortFailed,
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
	SandboxSwitching,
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
	SetupComplete,
	ShareCancelDenied,
	ShareChatUnsupported,
	ShareCommentTooLong,
	SharedAgentUnavailable,
	ShareDecisionConflict,
	ShareDecisionDenied,
	ShareDecisionFailed,
	ShareFailed,
	ShareLinkInactive,
	ShareLiveDenied,
	ShareNonceFailed,
	ShareNotActive,
	ShareNotFound,
	SharePermissionDenied,
	SharePreviewUnsupported,
	ShareProcessDenied,
	ShareReferencesDenied,
	ShareReplyDenied,
	ShareUnavailable,
	ShareVisitorNameTooLong,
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
	TakeoverIterationInvalid,
	TeamSetupInvalid,
	TeamSetupNotFound,
	TeamUnavailable,
	TitleRequired,
	TokenPricingInvalid,
	TokenStatsTimeout,
	TurnChanged,
	TurnNotFound,
	UnsupportedAction,
	UntilNotFound,
	UploadFileRequired,
	UpstreamUnavailable,
	UsedReadonly,
	UTCOffsetInvalid,
	VCSFailed,
	VCSRevisionNotFound,
	VisitEnded,
	VisitNotStarted,
	VisitorRequired,
	VisitorsFull,
	VisitorUnsupported,
	WakeFailed,
	WorkflowAgentsDeleted,
	WorkflowLanguageInvalid,
	WorkflowNameExists,
	WorkflowNameRequired,
	WorkflowNotFound,
	WorkflowNotPublished,
	WorkflowReferenceRenameFailed,
	WorkflowRepoNotFound,
	WorkflowVersionInvalid,
	WorkflowVersionNotFound,
	WorkflowVisibilityRequired,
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
