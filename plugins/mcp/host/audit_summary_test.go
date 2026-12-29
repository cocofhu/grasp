package mcp

import (
	"strings"
	"testing"
)

func TestFormatMCPAuditSummary_DoesNotLeakContentOrResult(t *testing.T) {
	t.Parallel()
	secret := "TOP_SECRET_PAYLOAD_" + strings.Repeat("x", 40)
	got := DescribeMCPAudit("register_artifact", map[string]any{
		"name":      "notes.md",
		"content":   secret,
		"arguments": map[string]any{"raw": secret},
	}, secret, false).Text
	if got != "register artifact notes.md" {
		t.Fatalf("got %q", got)
	}
	if strings.Contains(got, "TOP_SECRET") || strings.Contains(got, secret) {
		t.Fatalf("leaked secret into summary: %q", got)
	}

	hugeJSON := `{"summary":"` + strings.Repeat("leak", 80) + `"}`
	got = DescribeMCPAudit("get_artifact", map[string]any{"artifact_id": "art-research"}, hugeJSON, false).Text
	if got != "get artifact art-research" {
		t.Fatalf("success must not mine resultText: %q", got)
	}
	if strings.Contains(got, "leak") {
		t.Fatalf("leaked result body: %q", got)
	}
}

func TestFormatMCPAuditSummary_FailWithoutReasonKeepsAction(t *testing.T) {
	t.Parallel()
	got := DescribeMCPAudit("register_artifact", map[string]any{"name": "a.json"}, "", true).Text
	if got != "register artifact a.json" {
		t.Fatalf("got %q, want action without empty fail suffix", got)
	}
}

func TestFormatMCPAuditSummaryRedactsMultilineCredentials(t *testing.T) {
	t.Parallel()
	const pemType = "RSA PRIVATE" + " KEY"
	result := "request failed: -----BEGIN " + pemType + "-----\nsynthetic\n-----END " + pemType + "-----"
	if got := DescribeMCPAudit("register_artifact", nil, result, true).Reason; got != "****" {
		t.Fatalf("audit reason = %q, want a redaction mask", got)
	}
}

func TestWhitelistArgAndClipHelpers(t *testing.T) {
	t.Parallel()
	if got := whitelistArg(nil, "name"); got != "" {
		t.Fatalf("nil args: %q", got)
	}
	for _, key := range []string{"content", "status"} {
		if got := whitelistArg(map[string]any{key: "x"}, key); got != "" {
			t.Fatalf("non-whitelist key %q: %q", key, got)
		}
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
