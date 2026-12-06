package services

// GitHubDeviceStatus describes the state of a GitHub device authorization request.
//
//grasp:enum
type GitHubDeviceStatus string

const (
	GitHubDevicePending    GitHubDeviceStatus = "pending"
	GitHubDeviceAuthorized GitHubDeviceStatus = "authorized"
	GitHubDeviceDenied     GitHubDeviceStatus = "denied"
	GitHubDeviceExpired    GitHubDeviceStatus = "expired"
	GitHubDeviceError      GitHubDeviceStatus = "error"
	GitHubDeviceCancelled  GitHubDeviceStatus = "cancelled"
)

// CodexDeviceStatus describes the state of a Codex device authorization request.
//
//grasp:enum
type CodexDeviceStatus string

const (
	CodexDevicePending   CodexDeviceStatus = "pending"
	CodexDeviceSuccess   CodexDeviceStatus = "success"
	CodexDeviceExpired   CodexDeviceStatus = "expired"
	CodexDeviceDenied    CodexDeviceStatus = "denied"
	CodexDeviceError     CodexDeviceStatus = "error"
	CodexDeviceCancelled CodexDeviceStatus = "cancelled"
)

// DeviceLoginError identifies a failure in a GitHub or Codex device poll, including errors returned by the provider.
//
//grasp:enum
type DeviceLoginError string

const (
	DeviceLoginErrorUnset                 DeviceLoginError = ""
	DeviceLoginAliasTaken                 DeviceLoginError = "alias_taken"
	DeviceLoginCredentialUnavailable      DeviceLoginError = "credential_unavailable"
	DeviceLoginExchangeFailed             DeviceLoginError = "exchange_failed"
	DeviceLoginInvalidResponse            DeviceLoginError = "invalid_response"
	DeviceLoginInvalidRequest             DeviceLoginError = "invalid_request"
	DeviceLoginSaveFailed                 DeviceLoginError = "save_failed"
	DeviceLoginFlowDisabled               DeviceLoginError = "device_flow_disabled"
	DeviceLoginIncorrectClientCredentials DeviceLoginError = "incorrect_client_credentials"
)

// TeamSessionStatus tracks the lifecycle of a team bootstrap session.
//
//grasp:enum
type TeamSessionStatus string

const (
	TeamSessionStarting TeamSessionStatus = "starting"
	TeamSessionRunning  TeamSessionStatus = "running"
	TeamSessionReady    TeamSessionStatus = "ready"
	TeamSessionFailed   TeamSessionStatus = "failed"
)

// SoloPhase tracks a live Solo turn's progress.
//
//grasp:enum
type SoloPhase string

const (
	SoloPhasePreparing SoloPhase = "preparing"
	SoloPhaseRunning   SoloPhase = "running"
	SoloPhaseIdle      SoloPhase = ""
)

// SoloEvent identifies Solo-specific stream messages.
//
//grasp:enum
type SoloEvent string

const (
	SoloEventStatus    SoloEvent = "status"
	SoloEventPhase     SoloEvent = "phase"
	SoloEventModel     SoloEvent = "model"
	SoloEventExecution SoloEvent = "execution"
	SoloEventArtifact  SoloEvent = "artifact"
)

// CurrentKind classifies the current node shown on a run.
//
//grasp:enum
type CurrentKind string

const (
	CurrentKindAgent    CurrentKind = "agent"
	CurrentKindGate     CurrentKind = "gate"
	CurrentKindClarify  CurrentKind = "clarify"
	CurrentKindReview   CurrentKind = "review"
	CurrentKindTakeover CurrentKind = "takeover"
)

// InboxKind classifies the context of an inbox item.
//
//grasp:enum
type InboxKind string

const (
	InboxKindGate InboxKind = "gate"
	// InboxKindClarify is a react/approve node parked on a live conversation.
	InboxKindClarify InboxKind = "clarify"
	// InboxKindClarifyStarting is a clarify Agent whose sandbox is still booting:
	// listed in the inbox as a loading card, but with no conversation to serve.
	InboxKindClarifyStarting InboxKind = "clarify_starting"
	InboxKindNone            InboxKind = ""
)

// EnvSource identifies which layer supplied a Solo environment key. Project-sourced keys remain in older sessions.
//
//grasp:enum
type EnvSource string

const (
	EnvSourcePlatform   EnvSource = "platform"
	EnvSourceAgent      EnvSource = "agent"
	EnvSourceProject    EnvSource = "project"
	EnvSourceCredential EnvSource = "credential"
	EnvSourceSystem     EnvSource = "system"
)

// TokenStatsWindow selects the time range preset for token statistics.
//
//grasp:enum
type TokenStatsWindow string

const (
	TokenStatsWindow24h TokenStatsWindow = "24h"
	TokenStatsWindow7d  TokenStatsWindow = "7d"
	TokenStatsWindow30d TokenStatsWindow = "30d"
	TokenStatsWindow90d TokenStatsWindow = "90d"
	TokenStatsWindowAll TokenStatsWindow = "all"
	// TokenStatsWindowCustom is echoed when an explicit from/to range is used.
	TokenStatsWindowCustom TokenStatsWindow = "custom"
	TokenStatsWindowUnset  TokenStatsWindow = ""
)

// TokenStatsBucket sets the width of a time bucket in token statistics.
//
//grasp:enum
type TokenStatsBucket string

const (
	TokenStatsBucketHour  TokenStatsBucket = "hour"
	TokenStatsBucketDay   TokenStatsBucket = "day"
	TokenStatsBucketWeek  TokenStatsBucket = "week"
	TokenStatsBucketUnset TokenStatsBucket = ""
)

// TokenStatsKind identifies a workflow rank row or its aggregate remainder.
//
//grasp:enum
type TokenStatsKind string

const (
	TokenStatsKindWorkflow TokenStatsKind = "workflow"
	TokenStatsKindOther    TokenStatsKind = "other"
)

// GlobalTokenStatsSource filters aggregate token statistics by source.
//
//grasp:enum
type GlobalTokenStatsSource string

const (
	GlobalTokenStatsSourceAll      GlobalTokenStatsSource = "all"
	GlobalTokenStatsSourceWorkflow GlobalTokenStatsSource = "workflow"
	GlobalTokenStatsSourceSolo     GlobalTokenStatsSource = "solo"
	GlobalTokenStatsSourceUnset    GlobalTokenStatsSource = ""
)

// VcsSource identifies the action that produced a workspace commit.
//
//grasp:enum
type VcsSource string

const (
	VcsSourceSystem  VcsSource = "system"
	VcsSourceStudio  VcsSource = "studio"
	VcsSourceRestore VcsSource = "restore"
	VcsSourceUnset   VcsSource = ""
)

// CodexLoginStatus describes the health of a saved Codex credential.
//
//grasp:enum
type CodexLoginStatus string

const (
	CodexLoginOK           CodexLoginStatus = "ok"
	CodexLoginNeedsRelogin CodexLoginStatus = "needs_relogin"
	CodexLoginNetworkError CodexLoginStatus = "network_error"
)

// githubRefError classifies failures from resolving a GitHub reference.
//
//grasp:enum
type githubRefError string

const (
	githubErrNotFound     githubRefError = "not_found"
	githubErrUnauthorized githubRefError = "unauthorized"
	githubErrForbidden    githubRefError = "forbidden"
	githubErrRateLimited  githubRefError = "rate_limited"
	githubErrTimeout      githubRefError = "timeout"
	githubErrUpstream     githubRefError = "upstream"
	githubErrInvalid      githubRefError = "invalid"
	githubErrNone         githubRefError = ""
)

// referenceHint identifies guidance returned with a reference search result.
//
//grasp:enum
type referenceHint string

const (
	referenceHintNoRepo               referenceHint = "no_repo"
	referenceHintQueryTooShort        referenceHint = "query_too_short"
	referenceHintDiscussionCredential referenceHint = "discussion_credential"
	referenceHintDiscussionNoRepo     referenceHint = "discussion_no_repo"
	referenceHintNone                 referenceHint = ""
)

// notificationFilter selects the unread, read, or unfiltered notifications.
//
//grasp:enum
type notificationFilter string

const (
	notificationFilterAll    notificationFilter = "all"
	notificationFilterUnread notificationFilter = "unread"
	notificationFilterRead   notificationFilter = "read"
)

// settingSource identifies the effective source of an application setting.
//
//grasp:enum
type settingSource string

const (
	settingSourceEnv    settingSource = "env"
	settingSourceDB     settingSource = "db"
	settingSourceConfig settingSource = "config"
)

// SoloListFilter selects which Solo session statuses to list.
//
//grasp:enum
type SoloListFilter string

const (
	SoloListFilterUnset  SoloListFilter = ""
	SoloListFilterActive SoloListFilter = "active"
)

// referenceSearchSource describes how the results of a reference search were obtained.
//
//grasp:enum
type referenceSearchSource string

const (
	referenceSearchSourceSearch referenceSearchSource = "search"
	referenceSearchSourceNone   referenceSearchSource = "none"
	referenceSearchSourceExact  referenceSearchSource = "exact"
	referenceSearchSourceRecent referenceSearchSource = "recent"
)

// VcsPathOp records the operation represented by a workspace path change.
//
//grasp:enum
type VcsPathOp string

const (
	VcsPathOpBaseline VcsPathOp = "baseline"
	VcsPathOpRename   VcsPathOp = "rename"
	VcsPathOpRestore  VcsPathOp = "restore"
	VcsPathOpWrite    VcsPathOp = "write"
	VcsPathOpDelete   VcsPathOp = "delete"
)

// TeamResourceKind identifies a workspace or agent reported by team setup.
//
//grasp:enum
type TeamResourceKind string

const (
	TeamResourceKindAgent     TeamResourceKind = "agent"
	TeamResourceKindWorkspace TeamResourceKind = "workspace"
)

// tokenUsageOrder selects the ordering of token usage events.
//
//grasp:enum
type tokenUsageOrder string

const (
	tokenUsageOrderTotal tokenUsageOrder = "total"
	tokenUsageOrderCost  tokenUsageOrder = "cost"
)

// CredentialViewSource distinguishes personal workspace credentials from workflow declarations.
//
//grasp:enum
type CredentialViewSource string

const (
	CredentialViewSourceWorkspace CredentialViewSource = "workspace"
	CredentialViewSourceWorkflow  CredentialViewSource = "workflow"
)

// agentIconField identifies a recognized field inside an agent icon object.
//
//grasp:enum
type agentIconField string

const (
	agentIconFieldIconID agentIconField = "iconId"
	agentIconFieldColor  agentIconField = "color"
)

// agentIdentityField identifies fields checked by the agent identity validator.
//
//grasp:enum
type agentIdentityField string

const (
	agentIdentityFieldKind      agentIdentityField = "kind"
	agentIdentityFieldEmoji     agentIdentityField = "emoji"
	agentIdentityFieldEmojiID   agentIdentityField = "emojiId"
	agentIdentityFieldEmojis    agentIdentityField = "emojis"
	agentIdentityFieldEmojiKind agentIdentityField = "emojiKind"
)

// agentOutputMappingKey selects the product promoted into a preview workspace mapping.
//
//grasp:enum
type agentOutputMappingKey string

const (
	agentOutputMappingKeyResult      agentOutputMappingKey = "result"
	agentOutputMappingKeyPreviewPort agentOutputMappingKey = "preview_port"
)

// auditActorName identifies the reserved system audit actor.
//
//grasp:enum
type auditActorName string

const (
	auditActorNameSystem auditActorName = "system"
)
