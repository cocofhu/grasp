package handlers

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/cocofhu/grasp/internal/models"
	"github.com/cocofhu/grasp/internal/services"
)

func TestRunDiagnosticRoutesAndAudit(t *testing.T) {
	f := newDesktopFixture(t)
	f.h.Audit = services.NewAuditService(f.db)
	f.r.GET("/api/runs/:id/diagnostics", f.h.ExportRunDiagnostics)
	f.r.GET("/api/runs/:id/diagnostics/preview", f.h.PreviewRunDiagnostics)
	f.r.GET("/api/runs/:id/logs/export", f.h.ExportRunLogs)
	run := models.Run{ID: "run-with-logs", Status: "running", StartedAt: time.Now().UTC()}
	state := models.StateRun{RunID: run.ID, NodeID: "agent", Iteration: 1, Events: []models.AcpEvent{{Text: "private body", Kind: "message"}}, McpCalls: []models.McpCall{{Args: `{"api_key":"unverified-raw"}`}}}
	for _, row := range []any{&run, &state} {
		if err := f.db.Create(row).Error; err != nil {
			t.Fatal(err)
		}
	}
	get := func(path string, code int) *httptest.ResponseRecorder {
		t.Helper()
		res := httptest.NewRecorder()
		f.r.ServeHTTP(res, httptest.NewRequest(http.MethodGet, "/api/runs/"+path, nil))
		if res.Code != code {
			t.Fatalf("%s: %d %s", path, res.Code, res.Body.String())
		}
		return res
	}
	get("missing/diagnostics", 404)
	get(run.ID+"/diagnostics?content=yes", 400)
	preview := get(run.ID+"/diagnostics/preview", 200)
	if !strings.Contains(preview.Body.String(), `"mode":"live"`) {
		t.Fatal(preview.Body.String())
	}
	for _, q := range []string{"", "?content=1"} {
		res := get(run.ID+"/diagnostics"+q, 200)
		if res.Header().Get("Cache-Control") != "no-store" || !strings.Contains(res.Header().Get("Content-Disposition"), ".zip") {
			t.Fatal(res.Header())
		}
		if _, err := zip.NewReader(bytes.NewReader(res.Body.Bytes()), int64(res.Body.Len())); err != nil {
			t.Fatal(err)
		}
	}
	var audit []models.AuditEvent
	if err := f.db.Where("run_id = ? AND action = ?", run.ID, models.AuditActionRunDiagnostics).Order("occurred_at").Find(&audit).Error; err != nil || len(audit) != 2 {
		t.Fatalf("audit: %v %v", audit, err)
	}
	for i, a := range audit {
		raw, _ := json.Marshal(a.Payload)
		if a.Payload["includeContent"] != (i == 1) || a.ResourceID != run.ID || strings.Contains(string(raw), "private") {
			t.Fatalf("audit %d %s", i, raw)
		}
	}
	txt := get(run.ID+"/logs/export", 200).Body.String()
	if !strings.Contains(txt, "Unverified content withheld") || strings.Contains(txt, "private body") || strings.Contains(txt, "unverified-raw") {
		t.Fatal(txt)
	}
}
