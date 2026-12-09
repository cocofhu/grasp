package handlers_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"reflect"
	"testing"
	"time"

	solosession "github.com/cocofhu/grasp/internal/soloflow/session"
	"github.com/cocofhu/grasp/internal/workflow/workflowtest"

	"github.com/cocofhu/grasp/internal/models"
	"github.com/cocofhu/grasp/internal/reporting"
	"github.com/cocofhu/grasp/internal/run/runtest"
	"github.com/cocofhu/grasp/internal/tokenledger/ledgertest"
)

const ledgerContractFilters = "?from=2025-01-02&to=2025-01-02&granularity=day&timezone=UTC"

var ledgerContractTime = time.Date(2025, time.January, 2, 11, 0, 0, 0, time.UTC)

func requireLedgerHTTPContract(t *testing.T, w *httptest.ResponseRecorder, sample string, status int, normalize func(map[string]any)) {
	t.Helper()
	if w.Code != status || w.Header().Get("Content-Type") != "application/json; charset=utf-8" {
		t.Fatalf("%s status=%d type=%q body=%s, want JSON status %d", sample, w.Code, w.Header().Get("Content-Type"), w.Body, status)
	}
	var actual map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &actual); err != nil {
		t.Fatalf("%s: %v", sample, err)
	}
	if normalize != nil {
		normalize(actual)
	}
	data, err := os.ReadFile("testdata/tokenledger_http_contract.json")
	if err != nil {
		t.Fatal(err)
	}
	var snapshots map[string]map[string]any
	if err := json.Unmarshal(data, &snapshots); err != nil {
		t.Fatal(err)
	}
	want, ok := snapshots[sample]
	if !ok || !reflect.DeepEqual(actual, want) {
		t.Fatalf("%s: got %#v, want %#v", sample, actual, want)
	}
}

func seedLedgerHTTPSamples(t *testing.T, hn *harness, rows ...any) {
	t.Helper()
	for _, row := range rows {
		var err error
		switch row := row.(type) {
		case *ledgertest.Event:
			err = ledgertest.CreateEvent(hn.db, row)
		case *ledgertest.Report:
			err = ledgertest.CreateReports(hn.db, []ledgertest.Report{*row})
		default:
			err = hn.db.Create(row).Error
		}
		if err != nil {
			t.Fatalf("seed %T: %v", row, err)
		}
	}
}

func setLedgerHTTPPricing(t *testing.T, hn *harness) {
	t.Helper()
	_, err := reporting.SaveTokenPricing(hn.db, reporting.TokenPricing{
		Currency: reporting.TokenPricingCurrencyUSD,
		Models: map[string]reporting.TokenModelPrice{
			"metered-model": {Input: 2, Output: 4, CacheRead: 1, CacheWrite: 6},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
}

func TestLedgerReportingHTTPContracts(t *testing.T) {
	hn := newHarness(t)
	const platform = "/api/stats/platform-status"
	const analytics = "/api/stats/token"
	const events = "/api/stats/token/events"
	checkPlatform := func(sample string) {
		t.Helper()
		start := time.Now()
		w := hn.do(http.MethodGet, platform+"?timezone=UTC", nil)
		end := time.Now()
		requireLedgerHTTPContract(t, w, sample, http.StatusOK, func(body map[string]any) {
			raw, ok := body["asOf"].(string)
			stamp, err := time.Parse(time.RFC3339Nano, raw)
			if !ok || err != nil || stamp.Before(start) || stamp.After(end) {
				t.Fatalf("asOf=%v, want a timestamp in [%s, %s]", body["asOf"], start, end)
			}
			body["asOf"] = "<request-as-of>"
		})
	}
	setLedgerHTTPPricing(t, hn)
	checkPlatform("platform_unreported")
	requireLedgerHTTPContract(t, hn.do(http.MethodGet, analytics+ledgerContractFilters, nil), "analytics_empty", http.StatusOK, nil)
	stamp := ledgerContractTime
	seedLedgerHTTPSamples(t, hn,
		&ledgertest.Event{ID: 41, CreatedAt: stamp, Source: models.TokenLedgerSourceSolo, Status: models.TokenLedgerStatusOK, ModelKey: "metered-model"},
	)
	checkPlatform("platform_reported_zero")
	seedLedgerHTTPSamples(t, hn,
		&models.Run{ID: "active-ledger-run", Status: models.RunStatusRunning, StartedAt: stamp},
		&models.Run{ID: "queued-ledger-run", Status: models.RunStatusQueued, StartedAt: stamp},
		&ledgertest.Event{
			ID: 42, CreatedAt: stamp, Source: models.TokenLedgerSourceWorkflow, Phase: models.TokenLedgerPhaseProduction, Status: models.TokenLedgerStatusOK,
			WorkflowID: "ledger-workflow", WorkflowName: "Billing", RunID: "historic-ledger-run", RunTitle: "Contract run",
			NodeID: "summarize", NodeType: string(models.NodeTypeAgent), ModelKey: "metered-model",
			InputTokens: 100_000, OutputTokens: 50_000, CacheReadTokens: 25_000, CacheWriteTokens: 10_000,
		},
		&ledgertest.Event{
			ID: 43, CreatedAt: stamp, Source: models.TokenLedgerSourceSolo, Phase: models.TokenLedgerPhaseChat, Status: models.TokenLedgerStatusFailed,
			ThreadID: "ledger-thread", ModelKey: "unpriced-model", InputTokens: 4_200,
		},
		&ledgertest.Report{ID: "receipt-partial", CreatedAt: stamp, Source: models.TokenLedgerSourceSolo, ThreadID: "ledger-thread", Reported: true, Partial: true},
	)
	checkPlatform("platform_with_usage")
	for _, tc := range []struct {
		sample, path string
		status       int
	}{
		{"analytics", analytics + ledgerContractFilters, http.StatusOK},
		{"events_newest", events + ledgerContractFilters + "&page=1&pageSize=1", http.StatusOK},
		{"events_next", events + ledgerContractFilters + "&page=2&pageSize=1", http.StatusOK},
		{"events_empty", events + ledgerContractFilters + "&page=4&pageSize=1", http.StatusOK},
		{"events_cost_order", events + ledgerContractFilters + "&sort=cost&page=1&pageSize=1", http.StatusOK},
		{"events_page_defaults", events + ledgerContractFilters + "&page=-1&pageSize=invalid&source=solo", http.StatusOK},
		{"events_page_clamp", events + ledgerContractFilters + "&pageSize=999&source=workflow", http.StatusOK},
		{"stats_bad_range", analytics + "?from=bad", http.StatusBadRequest},
		{"stats_bad_range", events + "?from=bad", http.StatusBadRequest},
		{"stats_bad_offset", platform + "?utcOffsetMinutes=bad", http.StatusBadRequest},
	} {
		t.Run(tc.sample, func(t *testing.T) {
			requireLedgerHTTPContract(t, hn.do(http.MethodGet, tc.path, nil), tc.sample, tc.status, nil)
		})
	}
	requireLedgerHTTPContract(t, hn.doWithCookie(http.MethodGet, events, nil, ""), "session_required", http.StatusUnauthorized, nil)
}

func TestLedgerSoloTaskHTTPContracts(t *testing.T) {
	hn := newHarness(t)
	hn.h.Solo = solosession.NewSoloService(hn.db, nil, hn.h.Agents, nil)
	setLedgerHTTPPricing(t, hn)
	stamp := ledgerContractTime
	seedLedgerHTTPSamples(t, hn,
		&models.SoloSession{ID: "ledger-task", UserID: "admin", Status: models.SoloStatusRunning},
		&models.SoloSession{ID: "ledger-unreported", UserID: "admin", Status: models.SoloStatusRunning},
		&models.SoloSession{ID: "ledger-zero", UserID: "admin", Status: models.SoloStatusRunning},
		&models.SoloSession{ID: "ledger-hidden", UserID: "someone-else", Status: models.SoloStatusRunning},
		&ledgertest.Event{ID: 41, CreatedAt: stamp, Source: models.TokenLedgerSourceSolo, ThreadID: "ledger-task", ModelKey: "metered-model", InputTokens: 200_000},
		&ledgertest.Event{ID: 42, CreatedAt: stamp, Source: models.TokenLedgerSourceSolo, ThreadID: "ledger-task", ModelKey: "unpriced-model", CacheReadTokens: 7_000},
		&ledgertest.Event{ID: 43, CreatedAt: stamp, Source: models.TokenLedgerSourceWorkflow, ThreadID: "ledger-task", ModelKey: "metered-model", InputTokens: 900_000},
		&ledgertest.Report{ID: "available", CreatedAt: stamp, Source: models.TokenLedgerSourceSolo, ThreadID: "ledger-task", Reported: true, Partial: true},
		&ledgertest.Report{ID: "explicit-zero", CreatedAt: stamp, Source: models.TokenLedgerSourceSolo, ThreadID: "ledger-zero", Reported: true},
		&models.Run{ID: "ledger-linked-run", WorkflowID: "ledger-workflow", WorkflowName: "Billing", StartedAt: stamp},
		&runtest.Reference{ID: "ledger-run-ref", RunID: "ledger-linked-run", UserID: "admin", Kind: models.ReferenceKindSolo, Target: "ledger-task"},
	)
	for _, tc := range []struct {
		sample, id string
		status     int
	}{
		{"solo_task", "ledger-task", http.StatusOK},
		{"solo_unreported", "ledger-unreported", http.StatusOK},
		{"solo_reported_zero", "ledger-zero", http.StatusOK},
		{"solo_not_found", "ledger-hidden", http.StatusNotFound},
		{"solo_not_found", "ledger-missing", http.StatusNotFound},
	} {
		w := hn.do(http.MethodGet, "/api/solo/sessions/"+tc.id+"/task-info", nil)
		requireLedgerHTTPContract(t, w, tc.sample, tc.status, nil)
	}
}

func TestLedgerWorkspaceHTTPContracts(t *testing.T) {
	hn := newHarness(t)
	const path = "/api/workspace"
	stamp := ledgerContractTime
	updated := hn.db.Model(&models.Workspace{}).Where("id = ?", models.WorkspaceID).UpdateColumns(map[string]any{
		"name": "Ledger workspace", "created_at": stamp, "updated_at": stamp,
	})
	if updated.Error != nil || updated.RowsAffected != 1 {
		t.Fatalf("fix workspace fixture: %v, affected=%d", updated.Error, updated.RowsAffected)
	}
	requireLedgerHTTPContract(t, hn.do(http.MethodGet, path, nil), "workspace_unreported", http.StatusOK, nil)
	seedLedgerHTTPSamples(t, hn,
		&ledgertest.Event{ID: 41, CreatedAt: stamp, Source: models.TokenLedgerSourceSolo, ModelKey: "metered-model"},
	)
	requireLedgerHTTPContract(t, hn.do(http.MethodGet, path, nil), "workspace_reported_zero", http.StatusOK, nil)
	seedLedgerHTTPSamples(t, hn,
		&workflowtest.Definition{ID: "ledger-wf", Name: "Billing"},
		&ledgertest.Event{ID: 42, CreatedAt: stamp, Source: models.TokenLedgerSourceWorkflow, ModelKey: "metered-model", InputTokens: 9},
		&ledgertest.Event{ID: 43, CreatedAt: stamp, Source: models.TokenLedgerSourceSolo, ModelKey: "metered-model", OutputTokens: 12},
	)
	requireLedgerHTTPContract(t, hn.do(http.MethodGet, path, nil), "workspace_with_usage", http.StatusOK, nil)
	for _, tc := range []struct {
		method, sample string
		body           map[string]string
	}{
		{http.MethodPut, "workspace_put", map[string]string{"description": "Operations"}},
		{http.MethodPatch, "workspace_patch", map[string]string{"name": " Finance ", "unknownModelDisplayName": "Uncategorized"}},
	} {
		t.Run(tc.sample, func(t *testing.T) {
			start := time.Now()
			w := hn.do(tc.method, path, tc.body)
			end := time.Now()
			requireLedgerHTTPContract(t, w, tc.sample, http.StatusOK, func(body map[string]any) {
				var workspace models.Workspace
				if err := hn.db.First(&workspace, "id = ?", models.WorkspaceID).Error; err != nil {
					t.Fatal(err)
				}
				raw, ok := body["updatedAt"].(string)
				actual, err := time.Parse(time.RFC3339Nano, raw)
				if !ok || err != nil || !actual.Equal(workspace.UpdatedAt) || actual.Before(start) || actual.After(end) {
					t.Fatalf("updatedAt=%v, persisted %s, request [%s, %s]", body["updatedAt"], workspace.UpdatedAt, start, end)
				}
				body["updatedAt"] = "<persisted-updated-at>"
			})
		})
	}
	bad := hn.do(http.MethodPatch, path, map[string]string{"name": " "})
	requireLedgerHTTPContract(t, bad, "workspace_invalid_name", http.StatusBadRequest, nil)
}
