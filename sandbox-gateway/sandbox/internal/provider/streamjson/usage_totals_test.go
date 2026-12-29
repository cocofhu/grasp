package streamjson

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"backend/internal/provider"
)

func TestTerminalUsageTotalsReplaceStreamedSamples(t *testing.T) {
	const primary = `{"type":"assistant","message":{"model":"gpt-5","content":[],"usage":{"input_tokens":128,"output_tokens":32}}}`
	const helper = `{"type":"assistant","message":{"model":"helper","content":[],"usage":{"input_tokens":64,"output_tokens":16}}}`
	const qualifiedTotal = `{"type":"result","subtype":"success","session_id":"S1","usage":{"input_tokens":256,"output_tokens":64},"modelUsage":{"custom-local:gpt-5":{"inputTokens":256,"outputTokens":64}}}`
	for _, test := range []struct {
		name    string
		lines   []string
		want    map[string]provider.TokenUsage
		stop    string
		trailer string
	}{
		{"qualified native model alias", []string{primary, primary, qualifiedTotal}, map[string]provider.TokenUsage{"custom-local:gpt-5": {InputTokens: 256, OutputTokens: 64}}, "end_turn", ""},
		{"multiple model totals", []string{primary, helper, `{"type":"result","subtype":"success","modelUsage":{"route:gpt-5":{"inputTokens":128,"outputTokens":32,"cacheReadInputTokens":8,"cacheCreationInputTokens":4},"route:helper":{"inputTokens":64,"outputTokens":16,"cacheReadInputTokens":2,"cacheCreationInputTokens":1}}}`}, map[string]provider.TokenUsage{"route:gpt-5": {InputTokens: 128, OutputTokens: 32, CacheReadTokens: 8, CacheWriteTokens: 4}, "route:helper": {InputTokens: 64, OutputTokens: 16, CacheReadTokens: 2, CacheWriteTokens: 1}}, "end_turn", ""},
		{"flat native total", []string{primary, primary, `{"type":"result","subtype":"success","model":"gpt-5","usage":{"input_tokens":256,"output_tokens":64}}`}, map[string]provider.TokenUsage{"gpt-5": {InputTokens: 256, OutputTokens: 64}}, "end_turn", ""},
		{"missing terminal total keeps partial models", []string{primary, helper, `{"type":"result","subtype":"success"}`}, map[string]provider.TokenUsage{"gpt-5": {InputTokens: 128, OutputTokens: 32}, "helper": {InputTokens: 64, OutputTokens: 16}}, "end_turn", ""},
		{"empty terminal total keeps partial models", []string{primary, helper, `{"type":"result","subtype":"success","usage":{},"modelUsage":{"route:gpt-5":{"inputTokens":0,"outputTokens":0}}}`}, map[string]provider.TokenUsage{"gpt-5": {InputTokens: 128, OutputTokens: 32}, "helper": {InputTokens: 64, OutputTokens: 16}}, "end_turn", ""},
		{"repeated total is idempotent", []string{primary, qualifiedTotal, qualifiedTotal}, map[string]provider.TokenUsage{"custom-local:gpt-5": {InputTokens: 256, OutputTokens: 64}}, "end_turn", ""},
		{"failed turn still reports consumed total", []string{primary, primary, `{"type":"result","is_error":true,"result":"request failed","modelUsage":{"route:gpt-5":{"inputTokens":256,"outputTokens":64}}}`}, map[string]provider.TokenUsage{"route:gpt-5": {InputTokens: 256, OutputTokens: 64}}, "failed", ""},
		{"process failure keeps reported total", []string{primary, qualifiedTotal}, map[string]provider.TokenUsage{"custom-local:gpt-5": {InputTokens: 256, OutputTokens: 64}}, "end_turn", "exit 7\n"},
	} {
		t.Run(test.name, func(t *testing.T) {
			root := t.TempDir()
			binary := filepath.Join(root, "usage-cli")
			script := "#!/bin/sh\n"
			for _, line := range test.lines {
				script += "printf '%s\\n' '" + strings.ReplaceAll(line, "'", "'\"'\"'") + "'\n"
			}
			script += test.trailer
			if err := os.WriteFile(binary, []byte(script), 0o755); err != nil {
				t.Fatal(err)
			}
			session, err := New(Config{AgentName: provider.CodeBuddy, Bin: binary}).Open(context.Background(), context.Background(), provider.OpenOptions{Cwd: root}, nil, nil)
			if err != nil {
				t.Fatal(err)
			}
			defer session.Close()
			for turn := 1; turn <= 2; turn++ {
				result, err := session.Prompt(context.Background(), "continue", nil)
				if (err != nil) != (test.trailer != "") || result.StopReason != test.stop || !reflect.DeepEqual(result.Usage, test.want) {
					t.Fatalf("turn=%d usage=%+v stop=%s err=%v, want=%+v", turn, result.Usage, result.StopReason, err, test.want)
				}
				cumulative := map[string]provider.TokenUsage{}
				for model, usage := range test.want {
					cumulative[model] = provider.TokenUsage{InputTokens: usage.InputTokens * int64(turn), OutputTokens: usage.OutputTokens * int64(turn), CacheReadTokens: usage.CacheReadTokens * int64(turn), CacheWriteTokens: usage.CacheWriteTokens * int64(turn)}
				}
				if !reflect.DeepEqual(session.CumulativeUsage(), cumulative) {
					t.Fatalf("turn-local totals leaked across turns: got=%+v want=%+v", session.CumulativeUsage(), cumulative)
				}
			}
		})
	}
}

func TestClaudeSessionModelUsageIsReportedPerTurnAcrossResume(t *testing.T) {
	root := t.TempDir()
	counter := filepath.Join(root, "n")
	result := `{"type":"result","subtype":"success","session_id":"native-session","usage":{"input_tokens":100,"output_tokens":10},"modelUsage":{"route:gpt-5":{"inputTokens":%d,"outputTokens":%d}}}`
	script := fmt.Sprintf("#!/bin/sh\nn=$(cat '%[1]s' 2>/dev/null || echo 0); n=$((n+1)); echo $n > '%[1]s'\nprintf '%[2]s\\n' $((n*100)) $((n*10))\n", counter, result)
	binary := filepath.Join(root, "claude")
	if err := os.WriteFile(binary, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	p := New(Config{AgentName: provider.ClaudeCode, Bin: binary, ResumeFlag: "--resume"})
	want := map[string]provider.TokenUsage{"route:gpt-5": {InputTokens: 100, OutputTokens: 10}}
	resume := ""
	for open := range 2 {
		session, err := p.Open(context.Background(), context.Background(), provider.OpenOptions{Cwd: root, ResumeSessionID: resume}, nil, nil)
		if err != nil {
			t.Fatal(err)
		}
		for turn := range 2 {
			res, err := session.Prompt(context.Background(), "continue", nil)
			if err != nil || !reflect.DeepEqual(res.Usage, want) {
				t.Fatalf("open %d turn %d: usage=%+v err=%v", open, turn, res.Usage, err)
			}
		}
		resume = session.SessionID()
		session.Close()
	}
}

func TestCodeBuddySessionTotalsKeepMissingRequestsAndPartialTurns(t *testing.T) {
	root := t.TempDir()
	state := filepath.Join(root, "turn")
	if err := os.WriteFile(state, []byte("0"), 0o600); err != nil {
		t.Fatal(err)
	}
	phases := []struct {
		streamed, models, sessionCalls, want int
		failed, partial                      bool
	}{
		{6, 6, 7, 7, false, true},
		{5, 5, 12, 5, false, false},
		{1, 0, 0, 1, true, true},
		{3, 3, 16, 3, false, false},
		{0, 0, 16, 0, false, false}, // an explicitly reported zero stays present
	}
	script := "#!/bin/sh\nset -eu\nstep=$(cat '" + state + "')\nprintf '%s\n' \"$((step+1))\" > '" + state + "'\ncase \"$step\" in\n"
	assistant := `{"type":"assistant","session_id":"native-session","message":{"model":"gpt-5","content":[],"usage":{"input_tokens":128,"output_tokens":32,"cache_read_input_tokens":24}}}`
	for i, phase := range phases {
		script += fmt.Sprintf("%d)\n", i)
		for range phase.streamed {
			script += "printf '%s\n' '" + assistant + "'\n"
		}
		if phase.failed {
			script += "exit 7\n"
		} else {
			terminal := fmt.Sprintf(`{"type":"result","subtype":"success","session_id":"native-session","usage":{"input_tokens":%d,"output_tokens":%d,"cache_read_input_tokens":%d},"modelUsage":{"route:gpt-5":{"inputTokens":%d,"outputTokens":%d,"cacheReadInputTokens":%d}}}`, phase.sessionCalls*128, phase.sessionCalls*32, phase.sessionCalls*24, phase.models*104, phase.models*32, phase.models*24)
			script += "printf '%s\n' '" + terminal + "'\n"
		}
		script += ";;\n"
	}
	script += "esac\n"
	binary := filepath.Join(root, "codebuddy")
	if err := os.WriteFile(binary, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	session, err := New(Config{AgentName: provider.CodeBuddy, Bin: binary, ResumeFlag: "--resume"}).Open(context.Background(), context.Background(), provider.OpenOptions{Cwd: root}, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer session.Close()
	for i, phase := range phases {
		result, err := session.Prompt(context.Background(), "continue", nil)
		var total provider.TokenUsage
		for _, bucket := range result.Usage {
			total.InputTokens += bucket.InputTokens
			total.OutputTokens += bucket.OutputTokens
			total.CacheReadTokens += bucket.CacheReadTokens
		}
		want := provider.TokenUsage{InputTokens: int64(phase.want * 104), OutputTokens: int64(phase.want * 32), CacheReadTokens: int64(phase.want * 24)}
		if (err != nil) != phase.failed || total != want || result.UsagePartial != phase.partial {
			t.Fatalf("turn %d: usage=%+v partial=%v err=%v; want=%+v partial=%v failed=%v", i, result.Usage, result.UsagePartial, err, want, phase.partial, phase.failed)
		}
	}
}

// Recorded from claude 2.1 against an Anthropic-compatible endpoint: one API
// message with text and a tool call arrives as two assistant events sharing
// message.id and usage. A turn that ends without a result keeps one sample
// per message.
func TestClaudePartialUsageCountsEachMessageOnce(t *testing.T) {
	lines := []string{
		`{"type":"assistant","message":{"id":"msg_main_1","model":"claude-sonnet-4-5","content":[{"type":"text","text":"我先运行 date。"}],"usage":{"input_tokens":100,"output_tokens":1,"cache_read_input_tokens":5000,"cache_creation_input_tokens":0}}}`,
		`{"type":"assistant","message":{"id":"msg_main_1","model":"claude-sonnet-4-5","content":[{"type":"tool_use","id":"toolu_1","name":"Bash"}],"usage":{"input_tokens":100,"output_tokens":1,"cache_read_input_tokens":5000,"cache_creation_input_tokens":0}}}`,
		`{"type":"assistant","message":{"id":"msg_main_2","model":"claude-sonnet-4-5","content":[{"type":"text","text":"完成。"}],"usage":{"input_tokens":100,"output_tokens":3,"cache_read_input_tokens":5000,"cache_creation_input_tokens":0}}}`,
		`{"type":"assistant","message":{"id":"msg_main_2","model":"claude-sonnet-4-5","content":[{"type":"text","text":"再见。"}],"usage":{"input_tokens":100,"output_tokens":7,"cache_read_input_tokens":5000,"cache_creation_input_tokens":0}}}`,
	}
	root := t.TempDir()
	binary := filepath.Join(root, "claude")
	script := "#!/bin/sh\n"
	for _, line := range lines {
		script += "printf '%s\\n' '" + line + "'\n"
	}
	if err := os.WriteFile(binary, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	session, err := New(Config{AgentName: provider.ClaudeCode, Bin: binary}).Open(context.Background(), context.Background(), provider.OpenOptions{Cwd: root}, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer session.Close()
	result, err := session.Prompt(context.Background(), "run date", nil)
	want := map[string]provider.TokenUsage{"claude-sonnet-4-5": {InputTokens: 200, OutputTokens: 8, CacheReadTokens: 10000}}
	if err != nil || !reflect.DeepEqual(result.Usage, want) || !result.UsagePartial {
		t.Fatalf("usage=%+v partial=%v err=%v, want=%+v partial", result.Usage, result.UsagePartial, err, want)
	}
}

func TestClaudeResumedTotalExcludesPreviouslyChargedPartialUsage(t *testing.T) {
	root := t.TempDir()
	binary := filepath.Join(root, "claude")
	total := func(n int) string {
		return fmt.Sprintf(`{"type":"result","subtype":"success","session_id":"native","modelUsage":{"m":{"inputTokens":%d}}}`, n)
	}
	resume := ""
	var sum int64
	for i, tc := range []struct {
		line    string
		want    int64
		partial bool
	}{
		{total(100), 100, false},
		{`{"type":"assistant","session_id":"native","message":{"id":"msg","model":"m","usage":{"input_tokens":30}}}`, 30, true},
		{total(170), 40, false},
		{total(170), 0, false},
	} {
		script := "#!/bin/sh\nprintf '%s\\n' '" + tc.line + "'\n"
		if tc.partial {
			script += "exit 7\n"
		}
		if err := os.WriteFile(binary, []byte(script), 0o755); err != nil {
			t.Fatal(err)
		}
		// Restart the provider and process between every turn.
		p := New(Config{AgentName: provider.ClaudeCode, Bin: binary, ResumeFlag: "--resume"})
		session, err := p.Open(context.Background(), context.Background(), provider.OpenOptions{Cwd: root, StateDir: root, ResumeSessionID: resume}, nil, nil)
		if err != nil {
			t.Fatal(err)
		}
		result, err := session.Prompt(context.Background(), "continue", nil)
		resume = session.SessionID()
		session.Close()
		value, ok := result.Usage["m"]
		if (err != nil) != tc.partial || !ok || value.InputTokens != tc.want || result.UsagePartial != tc.partial {
			t.Fatalf("turn %d: result=%+v err=%v", i, result, err)
		}
		sum += value.InputTokens
	}
	if sum != 170 {
		t.Fatalf("total=%d want 170", sum)
	}
}
