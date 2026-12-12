package mcp

import (
	"strings"
	"testing"
)

func TestFormatMCPAuditSummary_CommonTools(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name    string
		tool    string
		args    map[string]any
		result  string
		isError bool
		want    string
		wantNot string
	}{
		{
			name: "read_artifact success",
			tool: "read_artifact",
			args: map[string]any{"name": "research.json", "content": "SECRET_SHOULD_NOT_LEAK"},
			want: "read artifact research.json",
		},
		{
			name: "write_artifact success",
			tool: "write_artifact",
			args: map[string]any{"name": "page.html", "content": "<html>huge</html>"},
			want: "write artifact page.html",
		},
		{
			name:    "write_artifact fail with args.error",
			tool:    "write_artifact",
			args:    map[string]any{"name": "page.html", "error": "content too large"},
			isError: true,
			want:    "write artifact page.html failed · content too large",
		},
		{
			name:    "read_artifact fail from resultText",
			tool:    "read_artifact",
			args:    map[string]any{"name": "missing.json"},
			result:  "read_artifact failed: not found",
			isError: true,
			want:    "read artifact missing.json failed · not found",
		},
		{
			name: "set_research",
			tool: "set_research",
			args: map[string]any{"title": "should not appear", "summary": "long body"},
			want: "write research research.json",
		},
		{
			name: "get_research",
			tool: "get_research",
			args: map[string]any{},
			want: "read research",
		},
		{
			name: "set_clarified_requirement",
			tool: "set_clarified_requirement",
			want: "write clarified requirement clarified_requirement.json",
		},
		{
			name: "get_clarified_requirement",
			tool: "get_clarified_requirement",
			want: "read clarified requirement",
		},
		{
			name: "set_plan",
			tool: "set_plan",
			want: "write plan plan.json",
		},
		{
			name: "get_plan",
			tool: "get_plan",
			want: "read plan",
		},
		{
			name: "set_implementation_result",
			tool: "set_implementation_result",
			want: "write implementation result implementation_result.json",
		},
		{
			name: "get_implementation_result",
			tool: "get_implementation_result",
			want: "read implementation result",
		},
		{
			name: "set_test_result",
			tool: "set_test_result",
			want: "write test result test_result.json",
		},
		{
			name: "get_test_result",
			tool: "get_test_result",
			want: "read test result",
		},
		{
			name: "set_review",
			tool: "set_review",
			want: "write review review.json",
		},
		{
			name: "get_review",
			tool: "get_review",
			want: "read review",
		},
		{
			name: "node_complete success",
			tool: "node_complete",
			args: map[string]any{"status": "success", "summary": "long agent summary must not leak"},
			want: "complete node · success",
		},
		{
			name:    "node_complete failed with short error",
			tool:    "node_complete",
			args:    map[string]any{"status": "failed", "error": "preview check"},
			isError: true,
			want:    "complete node · failed · preview check",
		},
		{
			name:    "node_complete failed without reason keeps action",
			tool:    "node_complete",
			args:    map[string]any{"status": "failed"},
			isError: true,
			want:    "complete node · failed",
		},
		{
			name: "get_history_detail with node_id",
			tool: "get_history_detail",
			args: map[string]any{"node_id": "research_2wn4"},
			want: "read history detail research_2wn4",
		},
		{
			name: "list_run_history",
			tool: "list_run_history",
			want: "read run history",
		},
		{
			name: "ask_question",
			tool: "ask_question",
			args: map[string]any{"questions": []any{map[string]any{"prompt": "secret prompt"}}},
			want: "ask question",
		},
		{
			name: "ask_form",
			tool: "ask_form",
			args: map[string]any{"fields": []any{map[string]any{"name": "db_url", "label": "库地址"}}},
			want: "ask form",
		},
		{
			name: "set_preflight",
			tool: "set_preflight",
			args: map[string]any{"summary": "secret env", "confirmed": true},
			want: "write preflight preflight.json",
		},
		{
			name: "get_preflight",
			tool: "get_preflight",
			want: "read preflight",
		},
		{
			name: "set_preview label",
			tool: "set_preview",
			args: map[string]any{"port": float64(8080), "label": "前端"},
			want: "register preview · 前端",
		},
		{
			name: "set_preview port only",
			tool: "set_preview",
			args: map[string]any{"port": 9090},
			want: "register preview · port 9090",
		},
		{
			name: "update_plan_status",
			tool: "update_plan_status",
			args: map[string]any{"id": "g1.1", "status": "done"},
			want: "update plan status · done",
		},
		{
			name: "list_artifacts",
			tool: "list_artifacts",
			want: "list artifacts",
		},
		{
			name:    "unknown tool never mcp prefix",
			tool:    "custom_tool",
			args:    map[string]any{"content": "nope"},
			want:    "call custom_tool",
			wantNot: "mcp ",
		},
		{
			name:    "unknown tool failure still semantic",
			tool:    "custom_tool",
			args:    map[string]any{"message": "boom"},
			isError: true,
			want:    "call custom_tool failed · boom",
			wantNot: "mcp custom_tool",
		},
		{
			name: "mcp/ prefix stripped",
			tool: "mcp/read_artifact",
			args: map[string]any{"name": "plan.json"},
			want: "read artifact plan.json",
		},
	}
	for _, tc := range cases {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			got := DescribeMCPAudit(tc.tool, tc.args, tc.result, tc.isError).Text
			if got != tc.want {
				t.Fatalf("got %q want %q", got, tc.want)
			}
			if tc.wantNot != "" && strings.Contains(got, tc.wantNot) {
				t.Fatalf("got %q must not contain %q", got, tc.wantNot)
			}
		})
	}
}

func TestFormatMCPAuditSummary_DoesNotLeakContentOrResult(t *testing.T) {
	t.Parallel()
	secret := "TOP_SECRET_PAYLOAD_" + strings.Repeat("x", 40)
	got := DescribeMCPAudit("write_artifact", map[string]any{
		"name":      "notes.md",
		"content":   secret,
		"arguments": map[string]any{"raw": secret},
	}, secret, false).Text
	if got != "write artifact notes.md" {
		t.Fatalf("got %q", got)
	}
	if strings.Contains(got, "TOP_SECRET") || strings.Contains(got, secret) {
		t.Fatalf("leaked secret into summary: %q", got)
	}

	hugeJSON := `{"summary":"` + strings.Repeat("leak", 80) + `"}`
	got = DescribeMCPAudit("read_artifact", map[string]any{"name": "research.json"}, hugeJSON, false).Text
	if got != "read artifact research.json" {
		t.Fatalf("success must not mine resultText: %q", got)
	}
	if strings.Contains(got, "leak") {
		t.Fatalf("leaked result body: %q", got)
	}
}

func TestFormatMCPAuditSummary_FailWithoutReasonKeepsAction(t *testing.T) {
	t.Parallel()
	got := DescribeMCPAudit("write_artifact", map[string]any{"name": "a.json"}, "", true).Text
	if got != "write artifact a.json" {
		t.Fatalf("got %q, want action without empty fail suffix", got)
	}
}

func TestFormatMCPAuditSummaryRedactsMultilineCredentials(t *testing.T) {
	t.Parallel()
	const pemType = "RSA PRIVATE" + " KEY"
	result := "request failed: -----BEGIN " + pemType + "-----\nsynthetic\n-----END " + pemType + "-----"
	if got := DescribeMCPAudit("write_artifact", nil, result, true).Reason; got != "****" {
		t.Fatalf("audit reason = %q, want a redaction mask", got)
	}
}

func TestFormatMCPAuditSummary_EdgeBranches(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name    string
		tool    string
		args    map[string]any
		result  string
		isError bool
		want    string
	}{
		{name: "empty tool becomes unknown", tool: "   ", want: "call unknown"},
		{name: "node_complete without status", tool: "node_complete", want: "complete node"},
		{name: "set_preview bare", tool: "set_preview", want: "register preview"},
		{name: "update_plan_status bare", tool: "update_plan_status", want: "update plan status"},
		{name: "get_root_cause", tool: "get_root_cause", want: "read root cause"},
		{name: "set_root_cause", tool: "set_root_cause", want: "write root cause root_cause.json"},
		{name: "unknown get stem", tool: "get_mystery", want: "call get_mystery"},
		{name: "unknown set stem", tool: "set_mystery", want: "call set_mystery"},
		{name: "join without name", tool: "read_artifact", args: map[string]any{}, want: "read artifact"},
		{
			name:    "error prefers message when error empty",
			tool:    "list_artifacts",
			args:    map[string]any{"message": "disk full"},
			isError: true,
			want:    "list artifacts failed · disk full",
		},
		{
			name:    "blob result ignored",
			tool:    "list_artifacts",
			result:  "{" + strings.Repeat("x", 200) + "}",
			isError: true,
			want:    "list artifacts",
		},
		{
			name:    "html blob ignored",
			tool:    "list_artifacts",
			result:  "<html>" + strings.Repeat("y", 200),
			isError: true,
			want:    "list artifacts",
		},
		{
			name:    "long plain text blob ignored",
			tool:    "list_artifacts",
			result:  strings.Repeat("z", 450),
			isError: true,
			want:    "list artifacts",
		},
		{
			name:    "clips long error and takes first sentence",
			tool:    "ask_question",
			args:    map[string]any{"error": strings.Repeat("错", 100) + "。后面不该出现"},
			isError: true,
			want:    "ask question failed · " + strings.Repeat("错", 80) + "…",
		},
		{
			name:    "english sentence split",
			tool:    "ask_question",
			args:    map[string]any{"error": "timeout waiting. more detail"},
			isError: true,
			want:    "ask question failed · timeout waiting",
		},
		{
			name:    "newline truncates reason",
			tool:    "ask_question",
			args:    map[string]any{"error": "line1\nline2"},
			isError: true,
			want:    "ask question failed · line1",
		},
	}
	for _, tc := range cases {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			got := DescribeMCPAudit(tc.tool, tc.args, tc.result, tc.isError).Text
			if got != tc.want {
				t.Fatalf("got %q want %q", got, tc.want)
			}
		})
	}
}

func TestWhitelistArgAndClipHelpers(t *testing.T) {
	t.Parallel()
	if got := whitelistArg(nil, "name"); got != "" {
		t.Fatalf("nil args: %q", got)
	}
	if got := whitelistArg(map[string]any{"content": "x"}, "content"); got != "" {
		t.Fatalf("non-whitelist key: %q", got)
	}
	if got := clipAuditRunes("abc", 0); got != "abc" {
		t.Fatalf("max<=0 should keep: %q", got)
	}
	if got := clipAuditRunes("  ", 10); got != "" {
		t.Fatalf("blank: %q", got)
	}
}

func TestAuditDescriptorContainsOnlyDisplayFields(t *testing.T) {
	s := DescribeMCPAudit("mcp/set_preview", map[string]any{
		"label": map[string]any{"private": "body"}, "port": 8080, "content": "private payload",
		"error": "token=examplevalue denied. More private content",
	}, "unrelated result", true)
	if s.Action != "set_preview_port" || s.Detail != "8080" || s.Reason != "token=**** denied" {
		t.Fatalf("unexpected audit fields: %+v", s)
	}
	if s.Text != "register preview · port 8080 failed · token=**** denied" {
		t.Fatalf("stored summary: %q", s.Text)
	}
}
