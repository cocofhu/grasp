package oneshot

import (
	"context"
	"fmt"
	"path/filepath"
	"strconv"
	"testing"

	"backend/internal/provider"
)

// sessionTotalCodec reports the running session total the script prints:
// each run prints the next value of a counter kept in a file.
type sessionTotalCodec struct {
	baseFake
	counter string
}

func (c sessionTotalCodec) Args(provider.OpenOptions, string, string) []string {
	return []string{"sh", "-c", fmt.Sprintf("n=$(cat %[1]q 2>/dev/null || echo 0); n=$((n+1)); echo $n > %[1]q; echo $n", c.counter)}
}

func (sessionTotalCodec) ParseLine(line []byte) ParseResult {
	n, _ := strconv.ParseInt(string(line), 10, 64)
	return ParseResult{SessionID: "native", StopReason: "end_turn", UsageIsTotal: true, UsageIsSessionTotal: true,
		Usage: map[string]provider.TokenUsage{"m": {InputTokens: 8 * n, OutputTokens: 2 * n}}}
}

func TestSessionTotalsBecomeTurnUsageAcrossProcessReplacement(t *testing.T) {
	p := NewProvider(sessionTotalCodec{counter: filepath.Join(t.TempDir(), "n")})
	want := provider.TokenUsage{InputTokens: 8, OutputTokens: 2}
	resume := ""
	for open := range 2 {
		session, err := p.Open(context.Background(), context.Background(), provider.OpenOptions{Cwd: t.TempDir(), ResumeSessionID: resume}, nil, nil)
		if err != nil {
			t.Fatal(err)
		}
		for turn := range 2 {
			result, err := session.Prompt(context.Background(), "continue", nil)
			if err != nil || result.Usage["m"] != want || result.UsagePartial {
				t.Fatalf("open %d turn %d: usage=%+v partial=%v err=%v", open, turn, result.Usage, result.UsagePartial, err)
			}
		}
		resume = session.SessionID()
		session.Close()
	}
}

func TestSessionTotalThatGoesBackwardsIsTakenAsTheTurn(t *testing.T) {
	var l sessionLedger
	if _, reset := l.modelDelta("", "s", map[string]provider.TokenUsage{"m": {InputTokens: 10}}); reset {
		t.Fatal("first total flagged")
	}
	usage, reset := l.modelDelta("", "s", map[string]provider.TokenUsage{"m": {InputTokens: 4}})
	if !reset || usage["m"].InputTokens != 4 {
		t.Fatalf("usage=%+v reset=%v", usage, reset)
	}
	if usage, reset := l.modelDelta("", "", map[string]provider.TokenUsage{"m": {InputTokens: 4}}); reset || usage["m"].InputTokens != 4 {
		t.Fatalf("sessionless usage=%+v reset=%v", usage, reset)
	}
}

func TestSessionTotalsStayPerTurnAcrossBackendRestart(t *testing.T) {
	counter, state := filepath.Join(t.TempDir(), "n"), t.TempDir()
	want := provider.TokenUsage{InputTokens: 8, OutputTokens: 2}
	resume := ""
	for backend := range 2 {
		p := NewProvider(sessionTotalCodec{counter: counter})
		session, err := p.Open(context.Background(), context.Background(), provider.OpenOptions{Cwd: t.TempDir(), ResumeSessionID: resume, StateDir: state}, nil, nil)
		if err != nil {
			t.Fatal(err)
		}
		result, err := session.Prompt(context.Background(), "continue", nil)
		if err != nil || result.Usage["m"] != want || result.UsagePartial {
			t.Fatalf("backend %d: usage=%+v partial=%v err=%v", backend, result.Usage, result.UsagePartial, err)
		}
		resume = session.SessionID()
		session.Close()
	}
}

func TestFlatSessionBaselineSurvivesBackendRestart(t *testing.T) {
	state := t.TempDir()
	var before, after sessionLedger
	before.reconcileFlat(state, "s", &provider.TokenUsage{InputTokens: 8}, nil)
	usage, uncertain := after.reconcileFlat(state, "s", &provider.TokenUsage{InputTokens: 16}, nil)
	if uncertain || usage["default"].InputTokens != 8 {
		t.Fatalf("usage=%+v uncertain=%v", usage, uncertain)
	}
}

func TestPartialCreditsMatchOnlyTheirOwnSessionModelAndBucket(t *testing.T) {
	var l sessionLedger
	l.modelDelta("", "native", map[string]provider.TokenUsage{"model": {InputTokens: 100}})
	l.recordPartial("", "native", map[string]provider.TokenUsage{"model": {InputTokens: 30, OutputTokens: 2, CacheReadTokens: 12, CacheWriteTokens: 5}})
	for _, step := range []struct {
		sid, model    string
		current, want provider.TokenUsage
		partial       bool
	}{
		{"other", "model", provider.TokenUsage{InputTokens: 10}, provider.TokenUsage{InputTokens: 10}, false},
		{"native", "helper", provider.TokenUsage{InputTokens: 20}, provider.TokenUsage{InputTokens: 20}, true},
		{"native", "model", provider.TokenUsage{InputTokens: 100}, provider.TokenUsage{}, true},
		{"native", "model", provider.TokenUsage{InputTokens: 115, OutputTokens: 9, CacheReadTokens: 12}, provider.TokenUsage{OutputTokens: 7}, true},
		{"native", "model", provider.TokenUsage{InputTokens: 170, OutputTokens: 10, CacheReadTokens: 15, CacheWriteTokens: 6}, provider.TokenUsage{InputTokens: 40, OutputTokens: 1, CacheReadTokens: 3, CacheWriteTokens: 1}, false},
	} {
		u, partial := l.modelDelta("", step.sid, map[string]provider.TokenUsage{step.model: step.current})
		if got, ok := u[step.model]; !ok || got != step.want || partial != step.partial {
			t.Fatalf("step=%+v got=%+v partial=%v", step, u, partial)
		}
	}
}
