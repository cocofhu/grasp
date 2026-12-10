package handlers_test

import (
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/cocofhu/grasp/internal/workflow/workflowtest"

	auditapi "github.com/cocofhu/grasp/internal/audit/api"
	"github.com/cocofhu/grasp/internal/config"
	auth "github.com/cocofhu/grasp/internal/identity/httpapi"
	"github.com/cocofhu/grasp/internal/models"
	"github.com/cocofhu/grasp/internal/sandboxgw"
	"github.com/cocofhu/grasp/internal/tokenledger/ledgertest"
	"github.com/cocofhu/grasp/internal/workspace"
)

func TestM4WorkspaceHTTPContract(t *testing.T) {
	hn := newHarness(t)
	contract := newM4HTTPContract(t, hn)
	const path = "/api/workspace"
	stamp := time.Date(2026, time.August, 10, 12, 0, 0, 0, time.UTC)
	load := func() models.Workspace {
		t.Helper()
		var row models.Workspace
		if err := hn.db.First(&row, "id = ?", models.WorkspaceID).Error; err != nil {
			t.Fatal(err)
		}
		return row
	}
	row := load()
	if err := hn.db.Model(&row).UpdateColumns(map[string]any{"created_at": stamp, "updated_at": stamp}).Error; err != nil {
		t.Fatal(err)
	}
	row = load()
	anonymous := httptest.NewRecorder()
	hn.r.ServeHTTP(anonymous, httptest.NewRequest(http.MethodGet, path, nil))
	contract.record("anonymous", anonymous, http.StatusUnauthorized)
	contract.request("empty", http.MethodGet, path, nil, http.StatusOK)
	contract.request("bad_body", http.MethodPut, path, 17, http.StatusBadRequest)
	contract.request("blank_name", http.MethodPatch, path, map[string]any{"name": " "}, http.StatusBadRequest)
	contract.request("long_alias", http.MethodPatch, path, map[string]any{"unknownModelDisplayName": strings.Repeat("a", 65)}, http.StatusBadRequest)
	if current := load(); current != row {
		t.Fatalf("failed update wrote row: %+v, was %+v", current, row)
	}
	seedM4HTTPRows(t, hn,
		&workflowtest.Definition{ID: "workspace-earlier", Name: "Earlier"},
		&workflowtest.Definition{ID: "workspace-later", Name: "Later"},
		&models.Run{ID: "workspace-run", WorkflowID: "workspace-earlier", Status: models.RunStatusCompleted},
		&models.StateRun{RunID: "workspace-run", NodeID: "node", Status: models.NodeRunStatusCompleted, Usage: &models.TokenUsage{InputTokens: 143, OutputTokens: 7}},
	)
	if err := ledgertest.Sync(hn.db); err != nil {
		t.Fatal(err)
	}
	contract.request("with_workflows_and_usage", http.MethodGet, path, nil, http.StatusOK)

	update := func(snapshot, method string, fields map[string]any) models.Workspace {
		t.Helper()
		before := time.Now()
		body := contract.request(snapshot, method, path, fields, http.StatusOK)
		after := time.Now()
		current := load()
		m4HTTPRequestTime(t, body, "updatedAt", current.UpdatedAt, before, after)
		return current
	}
	current := update("put_profile", http.MethodPut, map[string]any{"name": " Studio ", "description": " exact ", "unknownModelDisplayName": " Other ", "variables": []string{"ignored"}})
	if current.Name != "Studio" || current.Description != " exact " || current.UnknownModelDisplayName != "Other" || !current.CreatedAt.Equal(stamp) {
		t.Fatalf("unexpected persisted patch: %+v", current)
	}
	current = update("patch_clears_alias", http.MethodPatch, map[string]any{"name": nil, "unknownModelDisplayName": " "})
	if current.Name != "Studio" || current.Description != " exact " || current.UnknownModelDisplayName != "" {
		t.Fatalf("patch affected unrelated fields: %+v", current)
	}
	events, err := hn.h.Audit.ListAllMatching(auditapi.Filter{Action: models.AuditActionWorkspaceConfig}, 10)
	if err != nil || len(events) != 2 {
		t.Fatalf("workspace audit events: %v, err %v", events, err)
	}
	for i, changed := range [][]any{{"unknownModelDisplayName"}, {"name", "description", "unknownModelDisplayName"}} {
		event := events[i]
		if event.Actor != "admin" || event.ResourceType != "workspace" || event.Payload["name"] != "Studio" || !reflect.DeepEqual(event.Payload["changed"], changed) {
			t.Fatalf("unexpected workspace audit event: %+v", event)
		}
	}
	if err := hn.db.Delete(&current).Error; err != nil {
		t.Fatal(err)
	}
	contract.request("missing_profile", http.MethodGet, path, nil, http.StatusNotFound)
	contract.request("missing_profile_update", http.MethodPut, path, map[string]any{"name": " "}, http.StatusNotFound)
	if err := hn.db.Migrator().DropTable(&models.Workspace{}); err != nil {
		t.Fatal(err)
	}
	contract.request("profile_database_error", http.MethodGet, path, nil, http.StatusInternalServerError)
	hn.h.Workspace = nil
	contract.request("service_unavailable", http.MethodGet, path, nil, http.StatusInternalServerError)
	contract.assertGolden("workspace_m4_contract.json")
}

func TestM4WorkspaceSettingsHTTPContract(t *testing.T) {
	hn := newHarness(t)
	contract := newM4HTTPContract(t, hn)
	const path = "/api/settings"
	for _, key := range []string{"GRASP_NODE_AUTO_RETRY", "GRASP_SANDBOX_MEMORY_MB", "GRASP_CHAT_IDLE_SEC"} {
		t.Setenv(key, "")
	}
	memoryLimit, idleTimeout := sandboxgw.DefaultMemoryMB(), sandboxgw.AgentIdleTimeout()
	t.Cleanup(func() {
		sandboxgw.SetDefaultMemoryMB(memoryLimit)
		sandboxgw.SetAgentIdleTimeout(idleTimeout)
	})
	cfg := &config.Config{
		Engine:  config.EngineConfig{NodeAutoRetryMax: 2},
		Sandbox: config.SandboxConfig{IdleTTLMinutes: 60, MaxSandboxes: 15, MemoryMB: 8192, ChatIdleTimeoutSeconds: 1201},
	}
	hn.h.Settings = workspace.NewSettingsService(hn.db, nil, nil, func() *config.Config { return cfg })
	anonymous := httptest.NewRecorder()
	hn.r.ServeHTTP(anonymous, httptest.NewRequest(http.MethodGet, path, nil))
	contract.record("anonymous", anonymous, http.StatusUnauthorized)
	contract.request("defaults", http.MethodGet, path, nil, http.StatusOK)
	contract.request("unknown_field", http.MethodPut, path, map[string]any{"unknown": 1}, http.StatusBadRequest)
	contract.request("brand_requires_admin", http.MethodPut, path, map[string]any{"max_sandboxes": 4, "brand_product_name": "Denied"}, http.StatusForbidden)
	contract.request("null_brand_allows_scheduling", http.MethodPut, path, map[string]any{"max_sandboxes": 5, "brand_product_name": nil}, http.StatusOK)
	contract.request("memory_below_floor", http.MethodPut, path, map[string]any{"sandbox_memory_mb": 512}, http.StatusBadRequest)
	contract.request("idle_above_max", http.MethodPut, path, map[string]any{"agent_idle_timeout_minutes": 121}, http.StatusBadRequest)
	contract.request("sandbox_count_below_min", http.MethodPut, path, map[string]any{"max_sandboxes": 0}, http.StatusBadRequest)

	for name, body := range map[string]string{
		"trailing_json": `{"max_sandboxes":7} {}`,
		"body_limit":    `{"max_sandboxes":7,"brand_home_subtitle":"` + strings.Repeat("a", 16<<10) + `"}`,
	} {
		req := httptest.NewRequest(http.MethodPut, path, strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		req.AddCookie(&http.Cookie{Name: auth.CookieName, Value: hn.cookie})
		w := httptest.NewRecorder()
		hn.r.ServeHTTP(w, req)
		contract.record(name, w, http.StatusBadRequest)
	}
	enableAdmin(t, hn.db)
	contract.request("overlong_brand_does_not_apply_scheduling", http.MethodPut, path, map[string]any{"max_sandboxes": 13, "brand_product_name": strings.Repeat("a", 41)}, http.StatusBadRequest)
	contract.request("before_brand", http.MethodGet, path, nil, http.StatusOK)
	if err := hn.db.Exec(`CREATE TRIGGER reject_subtitle BEFORE INSERT ON settings
		WHEN NEW.key = 'brand_home_subtitle' BEGIN SELECT RAISE(ABORT, 'fixture write failure'); END`).Error; err != nil {
		t.Fatal(err)
	}
	contract.request("failed_final_write_rolls_back", http.MethodPut, path, map[string]any{"max_sandboxes": 13, "brand_product_name": "Rolled back", "brand_home_subtitle": "Fail"}, http.StatusBadRequest)
	contract.request("after_rollback", http.MethodGet, path, nil, http.StatusOK)
	if err := hn.db.Exec("DROP TRIGGER reject_subtitle").Error; err != nil {
		t.Fatal(err)
	}
	t.Setenv("GRASP_NODE_AUTO_RETRY", "2")
	contract.request("persist_and_ignore_locked", http.MethodPut, path, map[string]any{
		"max_sandboxes": 8, "node_auto_retry_max": 5, "sandbox_memory_mb": 0,
		"brand_product_name": " Acme ", "brand_home_subtitle": " Studio ",
	}, http.StatusOK)
	if idle := sandboxgw.AgentIdleTimeout(); idle != 1201*time.Second || sandboxgw.DefaultMemoryMB() != 0 {
		t.Fatalf("runtime defaults after settings update: idle=%s memory=%d", idle, sandboxgw.DefaultMemoryMB())
	}
	var lockedRows int64
	if err := hn.db.Model(&models.Setting{}).Where(map[string]any{"key": "node_auto_retry_max"}).Count(&lockedRows).Error; err != nil || lockedRows != 0 {
		t.Fatalf("env-locked value written: rows=%d err=%v", lockedRows, err)
	}
	t.Setenv("GRASP_NODE_AUTO_RETRY", "")
	contract.request("empty_brand_and_db_idle", http.MethodPut, path, map[string]any{"brand_product_name": "   ", "agent_idle_timeout_minutes": 25}, http.StatusOK)
	if idle := sandboxgw.AgentIdleTimeout(); idle != 25*time.Minute {
		t.Fatalf("runtime DB idle timeout = %s", idle)
	}
	if err := hn.db.Model(&models.Setting{}).Where(map[string]any{"key": "agent_idle_timeout_minutes"}).Update("value", "invalid db value").Error; err != nil {
		t.Fatal(err)
	}
	contract.request("invalid_db_value_falls_back", http.MethodGet, path, nil, http.StatusOK)
	contract.assertGolden("settings_m4_contract.json")
}
