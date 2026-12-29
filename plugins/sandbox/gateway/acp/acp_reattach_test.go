package acp

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/cocofhu/grasp/link"
)

func TestResumeTurnCommittedOutcomes(t *testing.T) {
	for _, tc := range []struct {
		name, text, stop string
		want             error
	}{
		{"complete", "first", "end_turn", nil},
		{"stuck", "first", "stuck", ErrAgentStuck},
		{"empty timeout", "", "timeout", ErrSandboxTurnTimeout},
		{"partial timeout", "first", "timeout", nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			op := link.TurnOperation("saved")
			events := []map[string]any{{"op": "event", "opId": op, "data": map[string]any{"type": "prompt_begin", "opId": op}}}
			if tc.text != "" {
				events = append(events, tagged(chunkFrame(tc.text), op))
			}
			done := tagged(doneFrame(), op)
			done["data"].(map[string]any)["stopReason"] = tc.stop
			events = append(events, done)
			numberOperationFrames(op, events)
			var prefix []json.RawMessage
			for _, frame := range events {
				raw, err := json.Marshal(frame)
				if err != nil {
					t.Fatal(err)
				}
				prefix = append(prefix, raw)
			}
			c := NewACPClient("localhost", 0)
			ctx := WithExecution(WithWorkerGeneration(t.Context(), "bound"), "saved", 3)
			ctx = WithTurnStream(ctx, len(prefix), prefix, nil)
			result, err := c.ResumeTurn(ctx, "saved", func(json.RawMessage) { t.Error("republished committed event") })
			if !errors.Is(err, tc.want) || result == nil || result.OpID != op || result.Narration != tc.text {
				t.Fatalf("resume=%+v err=%v", result, err)
			}
			if tc.want == ErrAgentStuck && !strings.Contains(err.Error(), "was stopped") {
				t.Fatalf("missing stuck explanation: %v", err)
			}
		})
	}
}

func TestResumeTurnWithoutCompletionRemainsPending(t *testing.T) {
	op := link.TurnOperation("saved")
	events := []map[string]any{tagged(chunkFrame("partial"), op)}
	numberOperationFrames(op, events)
	c := observerFixture(t, map[string]any{"op": "connected", "chatId": "chat", "sessionId": "native", "resumed": true, "eventLog": events}, nil)
	ctx := WithExecution(WithWorkerGeneration(t.Context(), "bound"), "saved", 3)
	if result, err := c.ResumeTurn(ctx, "saved", nil); result != nil || !errors.Is(err, ErrResumePending) {
		t.Fatalf("accepted an incomplete operation: %+v %v", result, err)
	}
}
