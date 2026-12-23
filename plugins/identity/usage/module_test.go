package tokenledger

import (
	"reflect"
	"testing"
	"time"

	"github.com/cocofhu/grasp/plugins/identity/usage/api"
	"github.com/cocofhu/grasp/plugins/identity/usage/api/tokens"
	"github.com/cocofhu/grasp/plugins/identity/usage/internal/app"
)

func TestUsageReportFromEntry(t *testing.T) {
	at := time.Unix(123, 0).UTC()
	entry := api.Entry{
		ID: "operation", Partial: true, At: at, Source: api.SourceConversation,
		Phase: api.PhaseChat, Status: api.StatusFailed, SessionID: "chat", SandboxID: 42,
		Usage: &api.Usage{InputTokens: 10, OutputTokens: 20, CacheReadTokens: 30, CacheWriteTokens: 40, LedgerRecorded: true},
		ByModel: map[string]api.ModelUsage{
			"m": {InputTokens: 1, OutputTokens: 2, CacheReadTokens: 3, CacheWriteTokens: 4, Source: api.ModelSourceBridge, Filled: true},
		},
	}
	want := app.UsageReport{
		ID: "operation", Partial: true, At: at, Source: tokens.TokenLedgerSourceConversation,
		Phase: tokens.TokenLedgerPhaseChat, Status: tokens.TokenLedgerStatusFailed, SessionID: "chat", SandboxID: 42,
		Usage: &tokens.TokenUsage{InputTokens: 10, OutputTokens: 20, CacheReadTokens: 30, CacheWriteTokens: 40, LedgerRecorded: true},
		ByModel: tokens.TokenUsageByModel{
			"m": {InputTokens: 1, OutputTokens: 2, CacheReadTokens: 3, CacheWriteTokens: 4, Source: tokens.TokenUsageSourceBridge, Filled: true},
		},
	}
	if got := usageReportFromEntry(entry); !reflect.DeepEqual(got, want) {
		t.Fatalf("report = %+v, want %+v", got, want)
	}
	if got := usageReportFromEntry(api.Entry{}); got.Usage != nil || got.ByModel != nil {
		t.Fatal("missing usage became a measurement")
	}
	zero := api.Entry{Usage: &api.Usage{}, ByModel: map[string]api.ModelUsage{}}
	if got := usageReportFromEntry(zero); got.Usage == nil || got.ByModel == nil {
		t.Fatal("an explicit zero measurement became missing")
	}
}
