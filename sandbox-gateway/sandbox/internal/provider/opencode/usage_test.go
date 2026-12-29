package opencode

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"backend/internal/provider"
)

const stepEvent = `{"type":"message.part.updated","properties":{"sessionID":"native","part":{"type":"step-finish","messageID":"m1","id":"p1","tokens":{"input":100,"output":10,"reasoning":2,"cache":{"read":4,"write":1}}}}}`

func stepSession(opts provider.OpenOptions) (*session, *recorder) {
	rec := &recorder{}
	s := newSession(nil, opts, nil, rec.add, nil)
	s.id, s.turn = "native", &activeTurn{}
	return s, rec
}

func TestFinishedStepsSurviveRestart(t *testing.T) {
	want := provider.TokenUsage{InputTokens: 100, OutputTokens: 12, CacheReadTokens: 4, CacheWriteTokens: 1}
	for _, stop := range []string{"end_turn", "cancelled", "failed"} {
		t.Run(stop, func(t *testing.T) {
			opts := provider.OpenOptions{StateDir: t.TempDir()}
			s, _ := stepSession(opts)
			s.onEvent([]byte(stepEvent))
			var first provider.TurnResult
			var err error
			if stop == "failed" {
				first, err = s.failTurn(context.Background(), s.turn, errors.New("server exited"))
			} else {
				first, err = s.finishTurn(context.Background(), s.turn, stop == "cancelled")
			}
			if first.StopReason != stop || (err != nil) != (stop != "end_turn") ||
				first.Usage["default"] != want || first.UsagePartial != (stop != "end_turn") {
				t.Fatalf("first turn=%+v err=%v", first, err)
			}

			opts.ResumeSessionID = s.id
			resumed, _ := stepSession(opts)
			resumed.onEvent([]byte(stepEvent))
			if resumed.turn.reported {
				t.Fatalf("replayed prior turn=%+v", resumed.turn.usage)
			}
			newPart := strings.Replace(stepEvent, "p1", "p2", 1)
			newMessage := strings.Replace(stepEvent, "m1", "m2", 1)
			for _, event := range []string{newPart, newMessage, stepEvent, newPart} {
				resumed.onEvent([]byte(event))
			}
			next, err := resumed.finishTurn(context.Background(), resumed.turn, false)
			if err != nil || next.UsagePartial || next.Usage["default"] != want.Plus(want) ||
				resumed.CumulativeUsage()["default"] != want.Plus(want) {
				t.Fatalf("resumed turn=%+v err=%v", next, err)
			}

			replay, rec := stepSession(opts)
			for _, event := range []string{newPart, newMessage, stepEvent} {
				replay.onEvent([]byte(event))
			}
			result, err := replay.finishTurn(context.Background(), replay.turn, false)
			done := rec.ofType("prompt_done")
			if err != nil || result.Usage != nil || len(done) != 1 || done[0]["usage"] != nil {
				t.Fatalf("only replays: turn=%+v err=%v frames=%v", result, err, done)
			}
		})
	}
}

func TestFinishedStepsStayWithNativeSession(t *testing.T) {
	opts := provider.OpenOptions{StateDir: t.TempDir()}
	s, _ := stepSession(opts)
	s.onEvent([]byte(stepEvent))
	s.endTurn()
	opts.ResumeSessionID = s.id
	other, _ := stepSession(opts)
	other.id = "replacement"
	other.onEvent([]byte(strings.Replace(stepEvent, "native", other.id, 1)))
	result, err := other.finishTurn(context.Background(), other.turn, false)
	if err != nil || result.UsagePartial || result.Usage["default"].InputTokens != 100 {
		t.Fatalf("replacement session: turn=%+v err=%v", result, err)
	}
	// A fresh directory lacks the resumed native session's checkpoint.
	opts.StateDir = t.TempDir()
	unknown, _ := stepSession(opts)
	unknown.onEvent([]byte(stepEvent))
	result, err = unknown.finishTurn(context.Background(), unknown.turn, false)
	if err != nil || !result.UsagePartial || result.Usage["default"].InputTokens != 100 {
		t.Fatalf("missing checkpoint: turn=%+v err=%v", result, err)
	}
}

func TestIncompleteStepsDoNotReserveUsage(t *testing.T) {
	s, rec := stepSession(provider.OpenOptions{})
	for _, invalid := range []string{`"messageID":"m1",`, `"id":"p1",`, `"input":100,`, `"output":10,`} {
		s.onEvent([]byte(strings.Replace(stepEvent, invalid, "", 1)))
	}
	if s.turn.reported {
		t.Fatalf("incomplete steps counted: %+v", s.turn.usage)
	}
	s.onEvent([]byte(stepEvent))
	result, err := s.finishTurn(context.Background(), s.turn, false)
	done := rec.ofType("prompt_done")
	if err != nil || result.Usage["default"].InputTokens != 100 || !result.UsagePartial ||
		len(done) != 1 || done[0]["usagePartial"] != true {
		t.Fatalf("corrected step: turn=%+v err=%v frames=%v", result, err, done)
	}
}

func TestFailedStepCheckpointKeepsProviderMemory(t *testing.T) {
	opts := provider.OpenOptions{StateDir: t.TempDir()}
	if err := os.WriteFile(filepath.Join(opts.StateDir, "usage"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	s, rec := stepSession(opts)
	s.onEvent([]byte(stepEvent))
	result, err := s.finishTurn(context.Background(), s.turn, false)
	done := rec.ofType("prompt_done")
	if err != nil || result.Usage["default"].InputTokens != 100 || !result.UsagePartial ||
		len(done) != 1 || done[0]["usagePartial"] != true {
		t.Fatalf("failed checkpoint: turn=%+v err=%v frames=%v", result, err, done)
	}
	replacement, _ := stepSession(opts)
	replacement.ledger = s.ledger
	replacement.onEvent([]byte(stepEvent))
	if replacement.turn.reported {
		t.Fatalf("replayed despite in-memory checkpoint: %+v", replacement.turn.usage)
	}
}

func TestOverlappingEnginesSettleEachStepOnce(t *testing.T) {
	opts := provider.OpenOptions{}
	a, _ := stepSession(opts)
	b, _ := stepSession(opts)
	a.ledger = New(Config{}).(openCodeProvider).ledger
	b.ledger = a.ledger
	a.onEvent([]byte(stepEvent))
	b.onEvent([]byte(stepEvent))
	b.onEvent([]byte(strings.Replace(stepEvent, "p1", "p2", 1)))
	first, err := a.finishTurn(context.Background(), a.turn, false)
	if err != nil || first.Usage["default"].InputTokens != 100 {
		t.Fatalf("first engine: turn=%+v err=%v", first, err)
	}
	next, err := b.finishTurn(context.Background(), b.turn, false)
	if err != nil || next.Usage["default"] != first.Usage["default"] {
		t.Fatalf("second engine: turn=%+v err=%v", next, err)
	}
}

func TestStepCheckpointKeepsRecentHistory(t *testing.T) {
	opts := provider.OpenOptions{StateDir: t.TempDir()}
	s, _ := stepSession(opts)
	s.onEvent([]byte(stepEvent))
	for i := range maxStepHistory {
		s.onEvent([]byte(strings.Replace(stepEvent, "p1", "other"+strconv.Itoa(i), 1)))
	}
	s.endTurn()
	b, unlock := s.ledger.Lock(opts.StateDir, s.stepKey())
	defer unlock()
	if len(b.Steps) != maxStepHistory || len(b.seen) != maxStepHistory {
		t.Fatalf("recorded=%d indexed=%d", len(b.Steps), len(b.seen))
	}
	resumed, _ := stepSession(opts)
	for _, i := range []int{0, maxStepHistory - 1} {
		resumed.onEvent([]byte(strings.Replace(stepEvent, "p1", "other"+strconv.Itoa(i), 1)))
	}
	if resumed.turn.reported {
		t.Fatalf("recent steps counted again: %+v", resumed.turn.usage)
	}
}
