package session

import (
	"context"
	"testing"

	conversationschema "github.com/cocofhu/grasp/plugins/conversation/records/schema"
	"github.com/cocofhu/grasp/plugins/identity/usage/api/tokens"
	"github.com/cocofhu/grasp/plugins/identity/usage/ledgertest"
)

// Usage the coding tool names keeps its model. Codex reports "default"; that
// is recorded under the turn's model instead of the unknown bucket.
func TestConversationLedgersUsageUnderTheTurnModel(t *testing.T) {
	for _, tc := range []struct {
		name, key, want string
		source          tokens.ModelTokenUsageSource
	}{
		{name: "named by the tool", key: "gpt-6.2-astra", want: "gpt-6.2-astra", source: tokens.TokenUsageSourceUpstream},
		// The fixture resolver runs every turn on fixture-model.
		{name: "unnamed usage", key: "default", want: "fixture-model", source: tokens.TokenUsageSourceBridge},
	} {
		t.Run(tc.name, func(t *testing.T) {
			acp, port := fakeACPServerFrames(t, map[string]any{
				"type": "prompt_done", "stopReason": "end_turn",
				"usage": map[string]any{tc.key: map[string]any{"inputTokens": 7, "outputTokens": 3}},
			})
			defer acp.Close()
			conversation, _, _, db := newConversationFixture(t, port, 3)
			ctx := context.Background()
			v, err := startWithMessage(t, conversation, "hello")
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _, _ = conversation.Close(ctx, v.ID, "alice") })
			var entry ledgertest.Event
			waitFor(t, "conversation usage ledger", func() bool {
				return ledgertest.FirstEvent(db.Where("session_id = ?", v.ID), &entry) == nil
			})
			if entry.Source != tokens.TokenLedgerSourceConversation || entry.ModelKey != tc.want || entry.ModelSource != tc.source || entry.InputTokens != 7 || entry.OutputTokens != 3 {
				t.Fatalf("ledger = %+v, want model %q", entry, tc.want)
			}
			var msgs []conversationschema.ConversationMessage
			waitFor(t, "conversation reply", func() bool {
				msgs, _ = conversation.Messages(v.ID, "alice")
				return len(msgs) == 2
			})
			if byModel := msgs[1].UsageByModel; len(byModel) != 1 || byModel[tc.want].InputTokens != 7 {
				t.Fatalf("reply usage = %+v, want model %q", byModel, tc.want)
			}
			var n int64
			_ = ledgertest.CountEvents(db.Where("session_id = ?", v.ID), &n)
			if n != 1 {
				t.Fatalf("turn ledgered %d times", n)
			}
		})
	}
}
