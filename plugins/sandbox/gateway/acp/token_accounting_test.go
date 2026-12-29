package acp

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"github.com/gorilla/websocket"

	"github.com/cocofhu/grasp/link"
	"github.com/cocofhu/grasp/plugins/usage/api/tokens"
)

func TestRetryUsageRetainsAllAttemptsWithoutLeakingOldErrors(t *testing.T) {
	first := &ChatResult{OpID: "first", Failed: true, ErrorText: "old auth error", Usage: &tokens.TokenUsage{InputTokens: 7, LedgerRecorded: true}}
	last := &ChatResult{OpID: "last", Narration: "success", Usage: &tokens.TokenUsage{OutputTokens: 3, LedgerRecorded: true}}
	merged := MergeAttemptUsage(first, last)
	if merged.Usage.Total() != 10 || !merged.Usage.LedgerRecorded || merged.Failed || merged.ErrorText != "" || merged.Narration != "success" {
		t.Fatalf("merged attempts=%+v", merged)
	}
	missing := MergeAttemptUsage(first, nil)
	if missing == nil || missing.Usage.Total() != 7 || missing.ErrorText != "" {
		t.Fatalf("usage dropped on failed retry: %+v", missing)
	}
}

func TestCancelledTurnPreservesUsageFromAcknowledgement(t *testing.T) {
	for _, partial := range []bool{false, true} {
		t.Run(map[bool]string{false: "no_reply", true: "partial_reply"}[partial], func(t *testing.T) {
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			h, p := wsServer(t, func(conn *websocket.Conn, op string, msg map[string]any) {
				switch op {
				case "connect":
					_ = conn.WriteJSON(connectedFrame(msg, "s"))
				case "chat":
					if partial {
						_ = conn.WriteJSON(tagged(chunkFrame("partial"), msg["opId"].(string)))
					}
					cancel()
				case "cancel":
					done := doneFrame()
					data := done["data"].(map[string]any)
					data["stopReason"] = "cancelled"
					data["usage"] = map[string]any{"m": map[string]int64{"inputTokens": 10, "outputTokens": 2, "cacheReadTokens": 3, "cacheWriteTokens": 4}}
					_ = conn.WriteJSON(tagged(done, msg["opId"].(string)))
				}
			})
			c := connectAndClient(t, h, p)
			result, err := c.ChatStructured(ctx, "hi", nil)
			if result == nil || result.Usage == nil || result.Usage.Total() != 19 || !result.Interrupted {
				t.Fatalf("lost cancelled turn usage: result=%+v err=%v", result, err)
			}
			if !partial && !errors.Is(err, context.Canceled) {
				t.Fatalf("cancel error=%v", err)
			}
		})
	}
}

func TestResumeTurnCountsDuplicateCompletionOnce(t *testing.T) {
	op := link.TurnOperation("original")
	done := firstDone(op)
	data := done["data"].(map[string]any)
	data["reportedAt"] = "2026-08-11T23:59:00Z"
	data["stopReason"] = "timeout"
	data["usage"] = map[string]any{"m": map[string]int{"inputTokens": 19}}
	snapshot := map[string]any{
		"op": "connected", "chatId": "chat", "sessionId": "native", "resumed": true,
		"eventLog": []any{done, done},
	}
	c := observerFixture(t, snapshot, nil)
	ctx := WithExecution(WithWorkerGeneration(t.Context(), "bound"), "original", 3)
	published := 0
	result, err := c.ResumeTurn(ctx, "original", func(json.RawMessage) { published++ })
	if !errors.Is(err, ErrSandboxTurnTimeout) || result == nil || result.Usage == nil || result.Usage.Total() != 19 ||
		result.OpID != op || result.EndedAt.UTC().Format("2006-01-02T15:04:05Z") != "2026-08-11T23:59:00Z" || published != 1 {
		t.Fatalf("resume accounting result=%+v err=%v published=%d", result, err, published)
	}
}
