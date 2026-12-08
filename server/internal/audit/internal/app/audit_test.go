package app

import (
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/cocofhu/grasp/internal/audit/api"
	"github.com/cocofhu/grasp/internal/databasetest"
	"github.com/cocofhu/grasp/internal/models"
	"github.com/cocofhu/grasp/internal/textutil"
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
		Actor:        ActorFromUsername("alice"),
		Action:       models.AuditActionWorkspaceConfig,
		ResourceType: "workspace",
		ResourceID:   "workspace",
		Outcome:      string(models.AuditOutcomeOK),
		Summary:      "update vars",
		Payload: map[string]any{
			"token": "should-mask",
			"ok":    "visible",
		},
	})
	s.Record(api.Record{
		Actor:        SystemActor(),
		Action:       models.AuditActionRunStart,
		ResourceType: "run",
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
		if ev.Action == models.AuditActionRunStart && !ev.Unattributable {
			t.Fatalf("system actor should be unattributable: %#v", ev)
		}
		if ev.Action == models.AuditActionWorkspaceConfig && (ev.Actor != "alice" || ev.Unattributable) {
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

	sys := ActorFromUsername("")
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
		rows[i] = strings.Repeat("x", 3000)
	}
	payload := MaskAuditPayload(map[string]any{
		"arguments":  rows,
		"mcpSummary": map[string]any{"action": "write_artifact", "detail": "plan.json"},
	})
	summary, ok := payload["mcpSummary"].(map[string]any)
	if payload["_truncated"] != true || !ok || summary["detail"] != "plan.json" {
		t.Fatalf("truncated payload lost its display metadata")
	}
}
