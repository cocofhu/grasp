package handlers_test

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
)

func TestInstallationAuditListExportAndPermission(t *testing.T) {
	hn := newHarness(t)

	// Configure installation → should write installation.config audit
	w := hn.seedInstallation(map[string]any{"name": "AuditInstallation", "description": "d"})
	if w.Code != http.StatusOK {
		t.Fatalf("configure installation: %d %s", w.Code, w.Body.String())
	}

	w = hn.do(http.MethodPatch, "/api/installation", map[string]any{"description": "updated"})
	if w.Code != http.StatusOK {
		t.Fatalf("update: %d %s", w.Code, w.Body.String())
	}

	// List audit (default 24h)
	w = hn.do(http.MethodGet, "/api/installation/audit?page=1&pageSize=20", nil)
	if w.Code != http.StatusOK {
		t.Fatalf("list audit: %d %s", w.Code, w.Body.String())
	}
	var page struct {
		Items []map[string]any `json:"items"`
		Total int              `json:"total"`
	}
	_ = json.Unmarshal(w.Body.Bytes(), &page)
	if page.Total < 1 {
		t.Fatalf("expected >=2 audit events, got %d body=%s", page.Total, w.Body.String())
	}
	body := w.Body.String()
	foundActor, foundConfig := false, false
	for _, it := range page.Items {
		if it["actor"] == "admin" && it["unattributable"] == false {
			foundActor = true
		}
		if it["action"] == "installation.config" {
			payload, _ := json.Marshal(it["payload"])
			foundConfig = foundConfig || strings.Contains(string(payload), "description")
		}
	}
	if !foundConfig {
		t.Fatalf("expected installation.config audit event: %s", body)
	}
	if !foundActor {
		t.Fatalf("expected attributable admin actor in events: %s", body)
	}

	// Export JSON → meta audit
	w = hn.do(http.MethodGet, "/api/installation/audit/export?format=json&time=all", nil)
	if w.Code != http.StatusOK {
		t.Fatalf("export json: %d %s", w.Code, w.Body.String())
	}
	if !strings.Contains(w.Header().Get("Content-Disposition"), "attachment") {
		t.Fatalf("missing content-disposition: %v", w.Header())
	}

	w = hn.do(http.MethodGet, "/api/installation/audit?page=1&pageSize=20&time=all&action=audit.export", nil)
	_ = json.Unmarshal(w.Body.Bytes(), &page)
	if page.Total < 1 {
		t.Fatalf("expected export meta-audit event, got %d", page.Total)
	}

	// Export text
	w = hn.do(http.MethodGet, "/api/installation/audit/export?format=text&time=all", nil)
	if w.Code != http.StatusOK {
		t.Fatalf("export text: %d %s", w.Code, w.Body.String())
	}
	if !strings.Contains(w.Body.String(), "Grasp Audit Export") {
		t.Fatalf("text export header missing: %s", w.Body.String())
	}

	// Permission deny via hook (simulates read-only member)
	hn.h.CanViewAudit = func(username string) bool {
		return false
	}
	w = hn.do(http.MethodGet, "/api/installation/audit?page=1&pageSize=20", nil)
	if w.Code != http.StatusForbidden {
		t.Fatalf("want 403 for denied audit, got %d %s", w.Code, w.Body.String())
	}
	w = hn.do(http.MethodGet, "/api/installation/audit/export?format=json", nil)
	if w.Code != http.StatusForbidden {
		t.Fatalf("want 403 for denied export, got %d %s", w.Code, w.Body.String())
	}
}
