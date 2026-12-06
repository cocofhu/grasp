package models

// TokenLedgerSource identifies the owner of a token usage event or report.
//
//grasp:enum
type TokenLedgerSource string

const (
	TokenLedgerSourceWorkflow TokenLedgerSource = "workflow"
	TokenLedgerSourceSolo     TokenLedgerSource = "solo"
)

// TokenLedgerPhase identifies the execution phase of a token usage event or report.
//
//grasp:enum
type TokenLedgerPhase string

const (
	TokenLedgerPhaseUnset       TokenLedgerPhase = ""
	TokenLedgerPhaseProduction  TokenLedgerPhase = "production"
	TokenLedgerPhaseInteractive TokenLedgerPhase = "interactive"
	TokenLedgerPhaseChat        TokenLedgerPhase = "chat"
)

// TokenLedgerStatus records the result of a metered turn in a token usage event or report.
//
//grasp:enum
type TokenLedgerStatus string

const (
	TokenLedgerStatusUnset     TokenLedgerStatus = ""
	TokenLedgerStatusOK        TokenLedgerStatus = "ok"
	TokenLedgerStatusFailed    TokenLedgerStatus = "failed"
	TokenLedgerStatusCancelled TokenLedgerStatus = "cancelled"
)

// ModelTokenUsageSource records model attribution on ModelTokenUsage.Source.
//
//grasp:enum
type ModelTokenUsageSource string

const (
	TokenUsageSourceUnset    ModelTokenUsageSource = ""
	TokenUsageSourceUpstream ModelTokenUsageSource = "upstream"
	TokenUsageSourceBridge   ModelTokenUsageSource = "via ACP_BRIDGE_MODEL"
	TokenUsageSourceUnknown  ModelTokenUsageSource = "unknown"
)
