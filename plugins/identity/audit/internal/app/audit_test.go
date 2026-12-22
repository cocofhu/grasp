package app

import (
	"encoding/json"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/cocofhu/grasp/internal/databasetest"
	"github.com/cocofhu/grasp/internal/models"
	"github.com/cocofhu/grasp/internal/textutil"
	"github.com/cocofhu/grasp/plugins/identity/audit/api"
)

func TestAuditMaskAndRecord(t *testing.T) {
	db, err := databasetest.OpenSQLiteTest(filepath.Join(t.TempDir(), "audit.db"))
	if err != nil {
		t.Fatal(err)
	}
	s := New(db)

	masked := MaskAuditPayload(map[string]any{
		"API_TOKEN": "super-secret",
		"region":    "cn-east",
		"nested":    map[string]any{"password": "p@ss", "ok": true},
	})
	if masked["API_TOKEN"] != textutil.SecretMask {
		t.Fatalf("API_TOKEN not masked: %#v", masked["API_TOKEN"])
	}
	if masked["region"] != "cn-east" {
		t.Fatalf("region should stay: %#v", masked["region"])
	}
	nested := masked["nested"].(map[string]any)
	if nested["password"] != textutil.SecretMask || nested["ok"] != true {
		t.Fatalf("nested mask failed: %#v", nested)
	}

	s.Record(api.Record{
		Actor:        api.ActorFromUsername("alice"),
		Action:       models.AuditActionInstallationConfig,
		ResourceType: "installation",
		ResourceID:   "installation",
		Outcome:      string(models.AuditOutcomeOK),
		Summary:      "update vars",
		Payload: map[string]any{
			"token": "should-mask",
			"ok":    "visible",
		},
	})
	s.Record(api.Record{
		Actor:        api.SystemActor(),
		Action:       "session.start",
		ResourceType: "session",
		ResourceID:   "run-1",
		Outcome:      string(models.AuditOutcomeOK),
		Summary:      "api start",
		Payload:      map[string]any{"trigger": "api"},
	})

	items, total, err := s.ListPage(api.Filter{Page: 1, PageSize: 20})
	if err != nil {
		t.Fatal(err)
	}
	if total != 2 || len(items) != 2 {
		t.Fatalf("list: total=%d len=%d", total, len(items))
	}
	for _, ev := range items {
		raw, _ := json.Marshal(ev.Payload)
		if strings.Contains(string(raw), "should-mask") || strings.Contains(string(raw), "super-secret") {
			t.Fatalf("plaintext secret in payload: %s", raw)
		}
		if ev.Action == "session.start" && !ev.Unattributable {
			t.Fatalf("system actor should be unattributable: %#v", ev)
		}
		if ev.Action == models.AuditActionInstallationConfig && (ev.Actor != "alice" || ev.Unattributable) {
			t.Fatalf("alice attribution: %#v", ev)
		}
	}

	from := time.Now().Add(-1 * time.Hour)
	_, total24, err := s.ListPage(api.Filter{From: &from, Page: 1, PageSize: 20})
	if err != nil {
		t.Fatal(err)
	}
	if total24 != 2 {
		t.Fatalf("window filter: total=%d", total24)
	}

	sys := api.ActorFromUsername("")
	if !sys.Unattributable || sys.Username != "system" {
		t.Fatalf("empty actor: %#v", sys)
	}
}

func TestMaskAuditPayloadValueHeuristics(t *testing.T) {
	masked := MaskAuditPayload(map[string]any{
		"form": map[string]any{
			"note": "use sk-abcdefghijklmnopqrstuvwxyz012345 and Bearer eyJhbGciOiJIUzI1NiJ9.payload.sig",
		},
		"arguments": map[string]any{
			"prompt": "password=SuperSecret99 please",
		},
		"safe": "hello",
	})
	form := masked["form"].(map[string]any)
	note, _ := form["note"].(string)
	if strings.Contains(note, "sk-abcdefghijklmnopqrstuvwxyz012345") {
		t.Fatalf("sk token not redacted in form: %s", note)
	}
	if !strings.Contains(note, textutil.SecretMask) {
		t.Fatalf("expected mask in form note: %s", note)
	}
	args := masked["arguments"].(map[string]any)
	prompt, _ := args["prompt"].(string)
	if strings.Contains(prompt, "SuperSecret99") {
		t.Fatalf("password value not redacted: %s", prompt)
	}
	if masked["safe"] != "hello" {
		t.Fatalf("safe field changed: %#v", masked["safe"])
	}
}

func TestMaskAuditPayloadRetainsSmallMCPSummary(t *testing.T) {
	rows := make([]any, 8)
	for i := range rows {
		rows[i] = strings.Repeat("界", 1000)
	}
	payload := MaskAuditPayload(map[string]any{
		"arguments":  rows,
		"mcpSummary": map[string]any{"action": "write_artifact", "detail": "plan.json"},
	})
	summary, ok := payload["mcpSummary"].(map[string]any)
	if payload["_truncated"] != true || !ok || summary["detail"] != "plan.json" {
		t.Fatalf("truncated payload lost its display metadata")
	}
	if preview := payload["preview"].(string); !utf8.ValidString(preview) || !strings.HasSuffix(preview, "…") {
		t.Fatal("payload preview must end at a UTF-8 boundary")
	}
	if keys := payload["keys"].([]string); !slices.Equal(keys, []string{"arguments", "mcpSummary"}) {
		t.Fatalf("summary keys = %v, want arguments then mcpSummary", keys)
	}
}

func TestMaskAuditPayloadKeyBoundaries(t *testing.T) {
	masked := MaskAuditPayload(map[string]any{
		"input_tokens": 4, "max-tokens": 100, "tokenCount": 6,
		"author": "alice", "authority": "registry",
		"APIKey": "private", "gitAccessToken": "private", "APP__SECRET": "private",
		"sandboxEnv": map[string]any{"example": "private"},
		"text":       strings.Repeat("x", 3999) + "🙂",
	})
	for key, want := range map[string]any{"input_tokens": 4, "max-tokens": 100, "tokenCount": 6, "author": "alice", "authority": "registry"} {
		if got := masked[key]; got != want {
			t.Errorf("%s = %v, want %v", key, got, want)
		}
	}
	for _, key := range []string{"APIKey", "gitAccessToken", "APP__SECRET", "sandboxEnv"} {
		if got := masked[key]; got != textutil.SecretMask {
			t.Errorf("sensitive field %s has no mask", key)
		}
	}
	if body := masked["text"].(string); !utf8.ValidString(body) || body != strings.Repeat("x", 3999)+"…" {
		t.Fatal("field preview must end at a UTF-8 boundary")
	}
}

func BenchmarkMaskAuditPayload(b *testing.B) {
	payload := map[string]any{
		"actor": "alice", "sandboxId": 21, "inputTokens": 345, "path": "docs/plan.md",
		"arguments":  map[string]any{"content": "Update the project plan and check the current milestone."},
		"mcpSummary": map[string]any{"action": "write_artifact", "detail": "plan.md"},
	}
	b.ReportAllocs()
	for b.Loop() {
		MaskAuditPayload(payload)
	}
}

func TestMaskAuditPayloadCompactCredentialKeys(t *testing.T) {
	for _, key := range []string{"accesstoken", "REFRESHTOKEN", "CLIENTSECRET", "dbpassword", "oauth", "X-Auth-Token"} {
		if got := MaskAuditPayload(map[string]any{key: "private"})[key]; got != textutil.SecretMask {
			t.Errorf("unmasked credential field %q", key)
		}
	}
}
