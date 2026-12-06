package apperr

import "slices"

// Codes currently translated by the API error catalog.
const (
	AccessDenied                   = "access_denied"
	AdminRequired                  = "admin_required"
	AgentBackendInvalid            = "agent_backend_invalid"
	AgentInvalid                   = "agent_invalid"
	AgentJSONDuplicate             = "agent_json_duplicate"
	AgentJSONInvalid               = "agent_json_invalid"
	AgentJSONMissing               = "agent_json_missing"
	AgentLanguageInvalid           = "agent_language_invalid"
	AgentModelConfigurationInvalid = "agent_model_configuration_invalid"
	AgentNameInvalid               = "agent_name_invalid"
	AgentNameTaken                 = "agent_name_taken"
	AgentNoBackend                 = "agent_no_backend"
	AgentNoCapabilities            = "agent_no_capabilities"
	AgentNotFound                  = "agent_not_found"
	AgentProtected                 = "agent_protected"
	AgentRenameRollbackFailed      = "agent_rename_rollback_failed"
	AgentServiceUnavailable        = "agent_service_unavailable"
	AgentTargetNameRequired        = "agent_target_name_required"
	AlreadyDone                    = "already_done"
	AnnotationFieldRequired        = "annotation_field_required"
	AnnotationScreenshotInvalid    = "annotation_screenshot_invalid"
	AnnotationSeqDuplicate         = "annotation_seq_duplicate"
	AnnotationSeqInvalid           = "annotation_seq_invalid"
	APIKeyNotFound                 = "api_key_not_found"
	APIKeyRequired                 = "api_key_required"
	APIServiceUnavailable          = "api_service_unavailable"
	ArtifactConflict               = "artifact_conflict"
	ArtifactDeleteRunActive        = "artifact_delete_run_active"
	ArtifactFileUnavailable        = "artifact_file_unavailable"
	ArtifactFilterConflict         = "artifact_filter_conflict"
	ArtifactInvalid                = "artifact_invalid"
	ArtifactNameInvalid            = "artifact_name_invalid"
	ArtifactNotFound               = "artifact_not_found"
	ArtifactPackUnavailable        = "artifact_pack_unavailable"
	ArtifactReadonly               = "artifact_readonly"
	ArtifactRecordNotFound         = "artifact_record_not_found"
	ArtifactRevisionInvalid        = "artifact_revision_invalid"
	ArtifactRunEnded               = "artifact_run_ended"
	ArtifactRunRunning             = "artifact_run_running"
	ArtifactServiceUnavailable     = "artifact_service_unavailable"
	ArtifactSessionBusy            = "artifact_session_busy"
	ArtifactVersionNotFound        = "artifact_version_not_found"
	AttachmentNotFound             = "attachment_not_found"
	AuditExportFailed              = "audit_export_failed"
	AuditFormatInvalid             = "audit_format_invalid"
	AuditFromInvalid               = "audit_from_invalid"
	AuditRequired                  = "audit_required"
	AuditToInvalid                 = "audit_to_invalid"
	AuditUnavailable               = "audit_unavailable"
	AuditViewDenied                = "audit_view_denied"
	AuthenticationRequired         = "authentication_required"
	BackupUnavailable              = "backup_unavailable"
	BaselineWorkflowUnavailable    = "baseline_workflow_unavailable"
	BindingsStaleModel             = "bindings_stale_model"
	BindingsStaleRepo              = "bindings_stale_repo"
	BlobIDInvalid                  = "blob_id_invalid"
	BlobReadFailed                 = "blob_read_failed"
	BlobStoreUnavailable           = "blob_store_unavailable"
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
	ClientMessageIDInvalid         = "client_message_id_invalid"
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
	CredentialEnvKeyInvalid        = "credential_env_key_invalid"
	CredentialHostInvalid          = "credential_host_invalid"
	CredentialHostMismatch         = "credential_host_mismatch"
	CredentialInvalid              = "credential_invalid"
	CredentialKnownHostsInvalid    = "credential_known_hosts_invalid"
	CredentialMissing              = "credential_missing"
	CredentialNameRequired         = "credential_name_required"
	CredentialNotFound             = "credential_not_found"
	CredentialProtocolMismatch     = "credential_protocol_mismatch"
	CredentialPurposeInvalid       = "credential_purpose_invalid"
	CredentialTargetRequired       = "credential_target_required"
	CredentialTokenInvalid         = "credential_token_invalid"
	CredentialTypeRequired         = "credential_type_required"
	CredentialUnavailable          = "credential_unavailable"
	CSRF                           = "csrf"
	DashboardUnavailable           = "dashboard_unavailable"
	DesktopControlUnavailable      = "desktop_control_unavailable"
	DesktopHolderInvalid           = "desktop_holder_invalid"
	DesktopPreviewUnavailable      = "desktop_preview_unavailable"
	DesktopStatusUnavailable       = "desktop_status_unavailable"
	DiagnosticsBusy                = "diagnostics_busy"
	DiagnosticsForbidden           = "diagnostics_forbidden"
	DiagnosticsInvalidOptions      = "diagnostics_invalid_options"
	DiagnosticsUnavailable         = "diagnostics_unavailable"
	DialogueNotFound               = "dialogue_not_found"
	DirectPreviewUnavailable       = "direct_preview_unavailable"
	DoctorSessionNotFound          = "doctor_session_not_found"
	EmbedSessionFailed             = "embed_session_failed"
	EmbedSessionInvalid            = "embed_session_invalid"
	EmbedTicketFailed              = "embed_ticket_failed"
	EmbedTicketInvalid             = "embed_ticket_invalid"
	EmbedUnavailable               = "embed_unavailable"
	EmptyReply                     = "empty_reply"
	FeedbackContentRequired        = "feedback_content_required"
	GateActionInvalid              = "gate_action_invalid"
	GateAlreadyResolved            = "gate_already_resolved"
	GateArtifactNotPrimary         = "gate_artifact_not_primary"
	GateFormRequired               = "gate_form_required"
	GateNotPending                 = "gate_not_pending"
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
	GraphCapsClarifyNeedsTool      = "graph_caps_clarify_needs_tool"
	GraphCapsClarifyReview         = "graph_caps_clarify_review"
	GraphCapsInteractionInvalid    = "graph_caps_interaction_invalid"
	GraphCapsInvalid               = "graph_caps_invalid"
	GraphCapsMissing               = "graph_caps_missing"
	GraphCapsRoundsNegative        = "graph_caps_rounds_negative"
	GraphCapsSchemaDuplicate       = "graph_caps_schema_duplicate"
	GraphCapsSchemaUnknown         = "graph_caps_schema_unknown"
	GraphCapsToolUngrantable       = "graph_caps_tool_ungrantable"
	GraphEdgeDangling              = "graph_edge_dangling"
	GraphEmpty                     = "graph_empty"
	GraphFanoutAmbiguous           = "graph_fanout_ambiguous"
	GraphInputHasIncoming          = "graph_input_has_incoming"
	GraphInputMissing              = "graph_input_missing"
	GraphInputMultiple             = "graph_input_multiple"
	GraphNudgeInvalid              = "graph_nudge_invalid"
	GraphOutputHasOutgoing         = "graph_output_has_outgoing"
	GraphOutputMissing             = "graph_output_missing"
	GraphTimeoutInvalid            = "graph_timeout_invalid"
	GraphUnknownNodeType           = "graph_unknown_node_type"
	ImageIndexInvalid              = "image_index_invalid"
	ImageNotFound                  = "image_not_found"
	ImportEdgeDangling             = "import_edge_dangling"
	ImportFieldMissing             = "import_field_missing"
	ImportJSONInvalid              = "import_json_invalid"
	ImportModeInvalid              = "import_mode_invalid"
	ImportRolledBack               = "import_rolled_back"
	ImportSchemaUnsupported        = "import_schema_unsupported"
	InvalidPermissionPreset        = "invalid_permission_preset"
	InvalidRequestBody             = "invalid_request_body"
	InvalidTTL                     = "invalid_ttl"
	IterationInvalid               = "iteration_invalid"
	IterationRequiresUntil         = "iteration_requires_until"
	KeepAliveRequired              = "keep_alive_required"
	KimiCodeAPIKeyOnly             = "kimi_code_api_key_only"
	LaunchModelNotClarify          = "launch_model_not_clarify"
	LaunchModelUnverifiable        = "launch_model_unverifiable"
	LimitInvalid                   = "limit_invalid"
	LimitTooLarge                  = "limit_too_large"
	LiveAcceptingWait              = "live_accepting_wait"
	LiveAcceptRetryOnly            = "live_accept_retry_only"
	LiveAcceptVariantRequired      = "live_accept_variant_required"
	LiveActionUnknown              = "live_action_unknown"
	LiveAdjustmentRequired         = "live_adjustment_required"
	LiveBusy                       = "live_busy"
	LiveCandidatesCountInvalid     = "live_candidates_count_invalid"
	LiveCandidatesCountMismatch    = "live_candidates_count_mismatch"
	LiveCandidatesFailed           = "live_candidates_failed"
	LiveCandidatesTooFew           = "live_candidates_too_few"
	LiveChangeRequired             = "live_change_required"
	LiveCurrentVariantMissing      = "live_current_variant_missing"
	LiveDisabled                   = "live_disabled"
	LiveDiscardingWait             = "live_discarding_wait"
	LiveDuplicate                  = "live_duplicate"
	LiveEffectRequired             = "live_effect_required"
	LiveElementRequired            = "live_element_required"
	LiveEventLogUnavailable        = "live_event_log_unavailable"
	LiveExtraVariantRange          = "live_extra_variant_range"
	LiveMarkKindUnknown            = "live_mark_kind_unknown"
	LiveMarkPointRange             = "live_mark_point_range"
	LiveMarkPointRequired          = "live_mark_point_required"
	LiveMarkPointsInvalid          = "live_mark_points_invalid"
	LiveMarksOpsOnly               = "live_marks_ops_only"
	LiveMarksTooMany               = "live_marks_too_many"
	LiveMarkTargetSelector         = "live_mark_target_selector"
	LiveMarkTargetsTooMany         = "live_mark_targets_too_many"
	LiveOpen                       = "live_open"
	LiveOpenSession                = "live_open_session"
	LiveOpUnknown                  = "live_op_unknown"
	LivePagePromptRequired         = "live_page_prompt_required"
	LivePagePromptTooLong          = "live_page_prompt_too_long"
	LivePageScopeGenerateOnly      = "live_page_scope_generate_only"
	LiveParamNameInvalid           = "live_param_name_invalid"
	LiveParamNumberInvalid         = "live_param_number_invalid"
	LiveParamsTooMany              = "live_params_too_many"
	LiveParamValueTooLong          = "live_param_value_too_long"
	LiveParamValueType             = "live_param_value_type"
	LivePositionInvalid            = "live_position_invalid"
	LiveReadyNeedsVariants         = "live_ready_needs_variants"
	LiveRefineVariantRequired      = "live_refine_variant_required"
	LiveReportCandidatesReady      = "live_report_candidates_ready"
	LiveReportNeedsContext         = "live_report_needs_context"
	LiveReportNoSession            = "live_report_no_session"
	LiveReportNotAllowed           = "live_report_not_allowed"
	LiveReportOtherAccepting       = "live_report_other_accepting"
	LiveReportSidInvalid           = "live_report_sid_invalid"
	LiveReportStateInvalid         = "live_report_state_invalid"
	LiveReportStateTransition      = "live_report_state_transition"
	LiveReportSwitchFirst          = "live_report_switch_first"
	LiveRetryUnsupported           = "live_retry_unsupported"
	LiveScanFailed                 = "live_scan_failed"
	LiveSessionEnded               = "live_session_ended"
	LiveSessionMissing             = "live_session_missing"
	LiveSessionStarted             = "live_session_started"
	LiveSidInvalid                 = "live_sid_invalid"
	LiveSidTaken                   = "live_sid_taken"
	LiveSteerReuse                 = "live_steer_reuse"
	LiveUnavailable                = "live_unavailable"
	LiveUnsupported                = "live_unsupported"
	LiveVariantCountRange          = "live_variant_count_range"
	LiveVariantMissing             = "live_variant_missing"
	LiveVariantNumberDuplicate     = "live_variant_number_duplicate"
	LiveVariantNumberInvalid       = "live_variant_number_invalid"
	LiveVariantsGenerating         = "live_variants_generating"
	LiveVariantsNotReady           = "live_variants_not_ready"
	LiveVariantsTooMany            = "live_variants_too_many"
	MainChatPrivate                = "main_chat_private"
	MainChatUnavailable            = "main_chat_unavailable"
	MaintenanceConflict            = "maintenance_conflict"
	MaintenanceUnavailable         = "maintenance_unavailable"
	ModelBindingInvalid            = "model_binding_invalid"
	ModelCatalogUnavailable        = "model_catalog_unavailable"
	ModelChoiceUnavailable         = "model_choice_unavailable"
	ModelConfigurationFailed       = "model_configuration_failed"
	ModelConfigurationNotFound     = "model_configuration_not_found"
	ModelConfigRequestInvalid      = "model_configuration_request_invalid"
	ModelConnectionFailed          = "model_connection_failed"
	ModelConnectionNotFound        = "model_connection_not_found"
	ModelConnectionRequestInvalid  = "model_connection_request_invalid"
	ModelDiscoveryFailed           = "model_discovery_failed"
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
	NodeFinishing                  = "node_finishing"
	NodeIterationRequired          = "node_iteration_required"
	NodeNotCurrent                 = "node_not_current"
	NodeNotFound                   = "node_not_found"
	NodePreviewChatUnsupported     = "node_preview_chat_unsupported"
	Nonce                          = "nonce"
	NoStandardAction               = "no_standard_action"
	NotAutoNode                    = "not_auto_node"
	NotHumanGate                   = "not_human_gate"
	NotificationRunRequired        = "notification_run_required"
	NotificationsUnavailable       = "notifications_unavailable"
	NotReviewSession               = "not_review_session"
	OnboardingAgentNameDuplicate   = "onboarding_agent_name_duplicate"
	OnboardingAgentNameFixed       = "onboarding_agent_name_fixed"
	OnboardingModelRequired        = "onboarding_model_required"
	OnboardingTemplateDuplicate    = "onboarding_template_duplicate"
	OnboardingTemplateRequired     = "onboarding_template_required"
	OnboardingTemplateUnknown      = "onboarding_template_unknown"
	OnboardingUnavailable          = "onboarding_unavailable"
	OpenCodeCatalogUnavailable     = "opencode_catalog_unavailable"
	PageInvalid                    = "page_invalid"
	PageSizeInvalid                = "page_size_invalid"
	PageSizeTooLarge               = "page_size_too_large"
	PausePending                   = "pause_pending"
	PortNotRegistered              = "port_not_registered"
	PreviewChatServiceUnavailable  = "preview_chat_service_unavailable"
	PreviewExpired                 = "preview_expired"
	PreviewFeedbackUnavailable     = "preview_feedback_unavailable"
	PreviewMessageInvalid          = "preview_message_invalid"
	PreviewMessageNotQueued        = "preview_message_not_queued"
	PreviewNotRegistered           = "preview_not_registered"
	PreviewReferenceKindInvalid    = "preview_reference_kind_invalid"
	PreviewReferencePrivate        = "preview_reference_private"
	PreviewSandboxGone             = "preview_sandbox_gone"
	PreviewShareCreateFailed       = "preview_share_create_failed"
	PreviewShareRevokeFailed       = "preview_share_revoke_failed"
	PreviewTicketFailed            = "preview_ticket_failed"
	PreviewTicketInvalid           = "preview_ticket_invalid"
	PreviewTicketUnavailable       = "preview_ticket_unavailable"
	PreviewTurnInvalid             = "preview_turn_invalid"
	PreviewUnavailable             = "preview_unavailable"
	ProjectNotFound                = "project_not_found"
	ProviderRequired               = "provider_required"
	QueueFull                      = "queue_full"
	QueueItemActive                = "queue_item_active"
	QueueItemCannotRemove          = "queue_item_cannot_remove"
	QueueItemIDRequired            = "queue_item_id_required"
	QueueOrderDuplicate            = "queue_order_duplicate"
	QueueOrderIncomplete           = "queue_order_incomplete"
	QueueOrderRequired             = "queue_order_required"
	RateLimited                    = "rate_limited"
	ReactFailed                    = "react_failed"
	ReactReviewUnsupported         = "react_review_unsupported"
	ReasoningEffortUnavailable     = "reasoning_effort_unavailable"
	ReferenceArtifactNotFound      = "reference_artifact_not_found"
	ReferenceGitHubInvalid         = "reference_github_invalid"
	ReferenceKindInvalid           = "reference_kind_invalid"
	ReferenceLaneInvalid           = "reference_lane_invalid"
	ReferenceLimit                 = "reference_limit"
	ReferenceNotSupported          = "reference_not_supported"
	ReferenceRevisionInvalid       = "reference_revision_invalid"
	ReferenceRevisionNotFound      = "reference_revision_not_found"
	ReferenceScopeUnavailable      = "reference_scope_unavailable"
	ReferenceSessionNotFound       = "reference_session_not_found"
	ReplyContentRequired           = "reply_content_required"
	RepoDirConflict                = "repo_dir_conflict"
	RepoDirInvalid                 = "repo_dir_invalid"
	RepoURLInvalid                 = "repo_url_invalid"
	RequestConflict                = "request_conflict"
	RequestFailed                  = "request_failed"
	RequestInvalid                 = "request_invalid"
	ResourceNotFound               = "resource_not_found"
	ResumeAdmissionFailed          = "resume_admission_failed"
	ResumeNodeMissing              = "resume_node_missing"
	ResumeNoHistory                = "resume_no_history"
	ResumeNoNode                   = "resume_no_node"
	ResumeOptionsInvalid           = "resume_options_invalid"
	ResumeStatusInvalid            = "resume_status_invalid"
	RetryDialogueUnsupported       = "retry_dialogue_unsupported"
	RetryForceConflict             = "retry_force_conflict"
	RetryNothing                   = "retry_nothing"
	ReviewBusy                     = "review_busy"
	ReviewConversationMissing      = "review_conversation_missing"
	ReviewNotPending               = "review_not_pending"
	ReviewPending                  = "review_pending"
	ReviewProducerMissing          = "review_producer_missing"
	ReviewProducerUnknown          = "review_producer_unknown"
	ReviewQueueFull                = "review_queue_full"
	ReviewSessionEnded             = "review_session_ended"
	ReviewSessionUnavailable       = "review_session_unavailable"
	ReviewShareRequired            = "review_share_required"
	ReviewValidationFailed         = "review_validation_failed"
	RunDeleteActive                = "run_delete_active"
	RunEnded                       = "run_ended"
	RunExecuting                   = "run_executing"
	RunInputRequired               = "run_input_required"
	RunNotFound                    = "run_not_found"
	RunNotRunning                  = "run_not_running"
	RunPriorityInvalid             = "run_priority_invalid"
	RunReadFailed                  = "run_read_failed"
	RunRepoDeleted                 = "run_repo_deleted"
	RunRepoUnbound                 = "run_repo_unbound"
	RunTagInvalid                  = "run_tag_invalid"
	RunTagsUnavailable             = "run_tags_unavailable"
	RunTriggerInvalid              = "run_trigger_invalid"
	SandboxAbortFailed             = "sandbox_abort_failed"
	SandboxBridgeNotReady          = "sandbox_bridge_not_ready"
	SandboxBusy                    = "sandbox_busy"
	SandboxCapacityUnavailable     = "sandbox_capacity_unavailable"
	SandboxDestroyBusy             = "sandbox_destroy_busy"
	SandboxIDInvalid               = "sandbox_id_invalid"
	SandboxIDRequired              = "sandbox_id_required"
	SandboxLimit                   = "sandbox_limit"
	SandboxLogUnavailable          = "sandbox_log_unavailable"
	SandboxNotFound                = "sandbox_not_found"
	SandboxNotReady                = "sandbox_not_ready"
	SandboxNotRunning              = "sandbox_not_running"
	SandboxRecoveryFailed          = "sandbox_recovery_failed"
	SandboxServiceUnavailable      = "sandbox_service_unavailable"
	SandboxSwitching               = "sandbox_switching"
	SecretEnvKey                   = "secret_env_key"
	SecretPlaceholderNewKey        = "secret_placeholder_new_key"
	SecretPlaceholderPublicValue   = "secret_placeholder_public_value"
	SelfReference                  = "self_reference"
	ServerHalting                  = "server_halting"
	ServiceTierUnavailable         = "service_tier_unavailable"
	SessionActive                  = "session_active"
	SessionBusy                    = "session_busy"
	SessionClosed                  = "session_closed"
	SessionCloseRequired           = "session_close_required"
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
	ShareCommentTooLong            = "share_comment_too_long"
	SharedAgentUnavailable         = "shared_agent_unavailable"
	ShareDecisionConflict          = "share_decision_conflict"
	ShareDecisionDenied            = "share_decision_denied"
	ShareDecisionFailed            = "share_decision_failed"
	ShareFailed                    = "share_failed"
	ShareLinkInactive              = "share_link_inactive"
	ShareLiveDenied                = "share_live_denied"
	ShareNonceFailed               = "share_nonce_failed"
	ShareNotActive                 = "share_not_active"
	ShareNotFound                  = "share_not_found"
	SharePermissionDenied          = "share_permission_denied"
	SharePreviewUnsupported        = "share_preview_unsupported"
	ShareProcessDenied             = "share_process_denied"
	ShareReferencesDenied          = "share_references_denied"
	ShareReplyDenied               = "share_reply_denied"
	ShareUnavailable               = "share_unavailable"
	ShareVisitorNameTooLong        = "share_visitor_name_too_long"
	SkillNotFound                  = "skill_not_found"
	SkillRequired                  = "skill_required"
	SoloQueueFull                  = "solo_queue_full"
	SoloUnavailable                = "solo_unavailable"
	SSHKeyExists                   = "ssh_key_exists"
	SSHKeyIDInvalid                = "ssh_key_id_invalid"
	SSHKeyInvalid                  = "ssh_key_invalid"
	SSHKeyLimit                    = "ssh_key_limit"
	SSHKeyNotFound                 = "ssh_key_not_found"
	SSHKeyRSATooShort              = "ssh_key_rsa_too_short"
	SSHKeysUnavailable             = "ssh_keys_unavailable"
	SSHKeyTypeUnsupported          = "ssh_key_type_unsupported"
	StatsRangeInvalid              = "stats_range_invalid"
	StatsTimezoneInvalid           = "stats_timezone_invalid"
	StatsWindowInvalid             = "stats_window_invalid"
	TakeoverIterationInvalid       = "takeover_iteration_invalid"
	TeamSetupInvalid               = "team_setup_invalid"
	TeamSetupNotFound              = "team_setup_not_found"
	TeamUnavailable                = "team_unavailable"
	TitleRequired                  = "title_required"
	TokenPricingInvalid            = "token_pricing_invalid"
	TokenStatsTimeout              = "token_stats_timeout"
	TurnChanged                    = "turn_changed"
	TurnNotFound                   = "turn_not_found"
	UnsupportedAction              = "unsupported_action"
	UntilNotFound                  = "until_not_found"
	UploadFileRequired             = "upload_file_required"
	UpstreamUnavailable            = "upstream_unavailable"
	UsedReadonly                   = "used_readonly"
	UTCOffsetInvalid               = "utc_offset_invalid"
	VCSFailed                      = "vcs_failed"
	VCSRevisionNotFound            = "vcs_revision_not_found"
	VisitEnded                     = "visit_ended"
	VisitNotStarted                = "visit_not_started"
	VisitorRequired                = "visitor_required"
	VisitorsFull                   = "visitors_full"
	VisitorUnsupported             = "visitor_unsupported"
	WakeFailed                     = "wake_failed"
	WorkflowAgentsDeleted          = "workflow_agents_deleted"
	WorkflowLanguageInvalid        = "workflow_language_invalid"
	WorkflowNameExists             = "workflow_name_exists"
	WorkflowNameRequired           = "workflow_name_required"
	WorkflowNotFound               = "workflow_not_found"
	WorkflowNotPublished           = "workflow_not_published"
	WorkflowReferenceRenameFailed  = "workflow_reference_rename_failed"
	WorkflowRepoNotFound           = "workflow_repo_not_found"
	WorkflowVersionInvalid         = "workflow_version_invalid"
	WorkflowVersionNotFound        = "workflow_version_not_found"
	WorkflowVisibilityRequired     = "workflow_visibility_required"
	WorkspaceChangeNotFound        = "workspace_change_not_found"
	WorkspaceChangesUnavailable    = "workspace_changes_unavailable"
	WorkspaceFileTooLarge          = "workspace_file_too_large"
	WorkspaceMissing               = "workspace_missing"
	WorkspaceNameRequired          = "workspace_name_required"
	WorkspaceUnavailable           = "workspace_unavailable"
	ZIPInvalid                     = "zip_invalid"
	ZIPPathInvalid                 = "zip_path_invalid"
	ZIPReadFailed                  = "zip_read_failed"
)

var codes = []string{
	AccessDenied,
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
	BackupUnavailable,
	BaselineWorkflowUnavailable,
	BindingsStaleModel,
	BindingsStaleRepo,
	BlobIDInvalid,
	BlobReadFailed,
	BlobStoreUnavailable,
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
	CSRF,
	DashboardUnavailable,
	DesktopControlUnavailable,
	DesktopHolderInvalid,
	DesktopPreviewUnavailable,
	DesktopStatusUnavailable,
	DiagnosticsBusy,
	DiagnosticsForbidden,
	DiagnosticsInvalidOptions,
	DiagnosticsUnavailable,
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
	GraphEmpty,
	GraphFanoutAmbiguous,
	GraphInputHasIncoming,
	GraphInputMissing,
	GraphInputMultiple,
	GraphNudgeInvalid,
	GraphOutputHasOutgoing,
	GraphOutputMissing,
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
	InvalidPermissionPreset,
	InvalidRequestBody,
	InvalidTTL,
	IterationInvalid,
	IterationRequiresUntil,
	KeepAliveRequired,
	KimiCodeAPIKeyOnly,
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
func Codes() []string { return slices.Clone(codes) }

// Registered reports whether code belongs to the browser error catalog.
func Registered(code string) bool { return slices.Contains(codes, code) }
