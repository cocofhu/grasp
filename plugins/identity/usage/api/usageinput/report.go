package usageinput

import (
	"context"
	"time"

	"github.com/cocofhu/grasp/plugins/identity/usage/api/tokens"
)

// Reporter accepts a measurement for one operation, including a replay or
// a final measurement that supersedes an earlier partial report.
type Reporter interface {
	Report(ctx context.Context, report Report)
}

// Report identifies the original operation across callers and retries.
// A nil Usage is unavailable. A non-nil zero Usage is a measured zero.
// ByModel preserves the model keys and attribution used for pricing.
type Report struct {
	// ID identifies the actual ACP operation, retained across replay/retries.
	ID        string
	Partial   bool // the bridge has not confirmed a final measurement yet
	At        time.Time
	Source    tokens.TokenLedgerSource
	Phase     tokens.TokenLedgerPhase
	Status    tokens.TokenLedgerStatus
	SessionID string
	SandboxID uint
	Usage     *tokens.TokenUsage
	ByModel   tokens.TokenUsageByModel
}
