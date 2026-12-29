package codex

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"backend/internal/provider"
)

func TestNativeUsageReplayAndInterruptions(t *testing.T) {
	s, rec := open(t, provider.OpenOptions{})
	request := provider.TokenUsage{InputTokens: 690, OutputTokens: 220, CacheReadTokens: 193523}
	var cumulative provider.TokenUsage
	for _, tc := range []struct {
		name                 string
		want                 *provider.TokenUsage
		partial, interrupted bool
	}{
		{"first", &request, false, false},
		{"replayed", &provider.TokenUsage{}, true, true},
		{"next", &request, false, false},
		{"interrupt", &request, true, true},
		{"regress", nil, true, false},
		{"malformed", nil, true, false},
		{"missing", nil, true, false},
		{"out-of-order", &request, true, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			rec.reset()
			result, err := prompt(t, s, nil, "usage-"+tc.name)
			if tc.interrupted && !errors.Is(err, context.Canceled) || !tc.interrupted && err != nil || result.UsagePartial != tc.partial {
				t.Fatalf("turn=%+v err=%v", result, err)
			}
			done := rec.ofType("prompt_done")
			if len(done) != 1 {
				t.Fatalf("prompt_done=%v", done)
			}
			if tc.want == nil {
				if result.Usage != nil || done[0]["usage"] != nil {
					t.Fatalf("missing data recorded as measured: result=%+v frame=%v", result, done)
				}
			} else {
				value, ok := result.Usage["default"]
				if !ok || value != *tc.want {
					t.Fatalf("turn=%+v want=%+v", result, *tc.want)
				}
				var usage map[string]provider.TokenUsage
				raw, _ := json.Marshal(done[0]["usage"])
				if err := json.Unmarshal(raw, &usage); err != nil {
					t.Fatal(err)
				}
				if value, ok := usage["default"]; !ok || value != *tc.want || (done[0]["usagePartial"] == true) != tc.partial {
					t.Fatalf("prompt_done=%v want=%+v partial=%v", done, *tc.want, tc.partial)
				}
				cumulative = cumulative.Plus(*tc.want)
			}
			if got := s.CumulativeUsage()["default"]; got != cumulative {
				t.Fatalf("cumulative=%+v want=%+v", got, cumulative)
			}
		})
	}
}

func TestNativeUsageSurvivesRunnerRestartAndStaysWithThread(t *testing.T) {
	opts := provider.OpenOptions{StateDir: t.TempDir()}
	s, _ := open(t, opts)
	first, err := prompt(t, s, nil, "usage-first")
	if err != nil {
		t.Fatal(err)
	}
	opts.ResumeSessionID = s.SessionID()
	_ = s.Close()
	resumed, _ := open(t, opts)
	replay, err := prompt(t, resumed, nil, "usage-replayed")
	if value, ok := replay.Usage["default"]; !errors.Is(err, context.Canceled) || !ok || value != (provider.TokenUsage{}) || !replay.UsagePartial {
		t.Fatalf("replayed turn=%+v err=%v", replay, err)
	}
	next, err := prompt(t, resumed, nil, "usage-next")
	if err != nil || next.Usage["default"] != first.Usage["default"] || next.UsagePartial {
		t.Fatalf("next turn=%+v err=%v", next, err)
	}
	opts.ResumeSessionID = "unrelated-thread"
	other, rec := open(t, opts)
	got, err := prompt(t, other, nil, "usage-first")
	// Without this thread's own checkpoint even a completed turn's only
	// snapshot might be a replay. Its usage is unknown, not measured zero.
	if err != nil || got.Usage != nil || !got.UsagePartial || len(other.CumulativeUsage()) != 0 {
		t.Fatalf("unrelated resumed thread without prior checkpoint=%+v err=%v", got, err)
	}
	if done := rec.ofType("prompt_done"); len(done) != 1 || done[0]["usage"] != nil {
		t.Fatalf("unattributable request reported as measured: %v", done)
	}
	next, err = prompt(t, other, nil, "usage-next")
	if err != nil || next.Usage["default"] != first.Usage["default"] || next.UsagePartial {
		t.Fatalf("next turn after checkpoint=%+v err=%v", next, err)
	}
}

func TestInterruptedResumeWithoutUsageCheckpoint(t *testing.T) {
	original, _ := open(t, provider.OpenOptions{StateDir: t.TempDir()})
	first, err := prompt(t, original, nil, "usage-first")
	if err != nil || first.Usage["default"].CacheReadTokens != 193523 {
		t.Fatalf("first turn=%+v err=%v", first, err)
	}
	// Restore the native thread without the Runner's previous checkpoint.
	opts := provider.OpenOptions{StateDir: t.TempDir(), ResumeSessionID: original.SessionID()}
	_ = original.Close()
	resumed, rec := open(t, opts)
	if resumed.SessionID() != opts.ResumeSessionID {
		t.Fatal("expected the same native thread")
	}
	replay, err := prompt(t, resumed, nil, "usage-replayed")
	if !errors.Is(err, context.Canceled) || replay.Usage != nil || len(resumed.CumulativeUsage()) != 0 {
		t.Fatalf("unattributable replay=%+v cumulative=%+v err=%v", replay, resumed.CumulativeUsage(), err)
	}
	if done := rec.ofType("prompt_done"); len(done) != 1 || done[0]["usage"] != nil {
		t.Fatalf("unattributable request reported as measured: %v", done)
	}
	// The replay still established a checkpoint for a subsequent restart.
	_ = resumed.Close()
	again, _ := open(t, opts)
	next, err := prompt(t, again, nil, "usage-next")
	if err != nil || next.Usage["default"] != first.Usage["default"] || next.UsagePartial {
		t.Fatalf("next turn=%+v err=%v", next, err)
	}
}

func TestUsageWithoutCheckpointKeepsMeasurableGrowth(t *testing.T) {
	request := provider.TokenUsage{InputTokens: 690, OutputTokens: 220, CacheReadTokens: 193523}
	for _, tc := range []struct {
		name, resume, prompt string
		interrupted, partial bool
	}{
		{"new thread single request", "", "usage-first", false, false},
		{"new thread after failed resume", "thread-gone", "usage-first", false, false},
		{"interrupted new thread single request", "", "usage-interrupt", true, true},
		{"interrupted resume after replay", "previous", "usage-replay-growth", true, true},
		{"completed resume after replay", "previous", "usage-replay-completed", false, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s, rec := open(t, provider.OpenOptions{ResumeSessionID: tc.resume})
			res, err := prompt(t, s, nil, tc.prompt)
			if tc.interrupted && !errors.Is(err, context.Canceled) || !tc.interrupted && err != nil ||
				res.UsagePartial != tc.partial || res.Usage["default"] != request || s.CumulativeUsage()["default"] != request {
				t.Fatalf("result=%+v cumulative=%+v err=%v", res, s.CumulativeUsage(), err)
			}
			if done := rec.ofType("prompt_done"); len(done) != 1 || done[0]["usage"] == nil || (done[0]["usagePartial"] == true) != tc.partial {
				t.Fatalf("prompt_done=%v want partial=%v", done, tc.partial)
			}
		})
	}
}

func TestInitialMissingLastAndCacheWriteAttribution(t *testing.T) {
	s := &session{threadID: "thread", ledger: &provider.UsageLedger[threadUsage]{}}
	initial := usageSnapshot{Input: new(int64(100)), Output: new(int64(3)), CacheRead: 50, CacheWrite: 20}
	growth := usageSnapshot{Input: new(int64(115)), Output: new(int64(9)), CacheRead: 55, CacheWrite: 23}
	unknown := turnUsage{}
	unknown.observe(initial, usageSnapshot{})
	if u, partial := s.settleUsage(unknown); u != nil || !partial {
		t.Fatalf("unavailable initial request: usage=%+v partial=%v", u, partial)
	}
	turn := turnUsage{}
	turn.observe(growth, usageSnapshot{})
	want := provider.TokenUsage{InputTokens: 7, OutputTokens: 6, CacheReadTokens: 5, CacheWriteTokens: 3}
	if u, partial := s.settleUsage(turn); u["default"] != want || partial {
		t.Fatalf("known baseline: usage=%+v partial=%v", u, partial)
	}
	unknown.observe(growth, usageSnapshot{})
	s.threadID = "another"
	if u, partial := s.settleUsage(unknown); u["default"] != want || !partial {
		t.Fatalf("first request unknown, later increase known: usage=%+v partial=%v", u, partial)
	}
}
