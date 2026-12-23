package handlers_test

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/cocofhu/grasp/internal/plugintest"
	"github.com/cocofhu/grasp/kernel/lifecycle"
	"github.com/cocofhu/grasp/plugins/agent-loop/browser"
	"github.com/cocofhu/grasp/plugins/http/internal/version"
)

func TestRootHTTPProbesContract(t *testing.T) {
	hn := newHarness(t)
	wire := newM4HTTPContract(t, hn)
	request := func(path string) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		hn.r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, path, nil))
		return w
	}
	restore := version.Override("")
	wire.record("no_commit", request("/api/health"), http.StatusOK)
	restore()
	restore = version.Override(" 0123456789ABCDEF ")
	defer restore()
	hn.h.Browser = &browser.Service{}
	wire.record("commit_and_vnc", request("/api/health"), http.StatusOK)
	wire.record("live", request("/api/live"), http.StatusOK)
	sqlDB, err := hn.db.DB()
	if err != nil {
		t.Fatal(err)
	}
	if err := sqlDB.Close(); err != nil {
		t.Fatal(err)
	}
	wire.record("db_error", request("/api/health"), http.StatusServiceUnavailable)
	hn.h.Shutdown = lifecycle.NewCoordinator(30 * time.Second)
	hn.shutdownCoordinator().BeginDraining()
	fields := rootDiagnosticFields(t, wire.record("draining_over_db_error", request("/api/health"), http.StatusServiceUnavailable))
	seconds, ok := fields["grace_remaining_seconds"].(json.Number)
	if !ok {
		t.Fatalf("grace seconds = %#v", fields["grace_remaining_seconds"])
	}
	remaining, err := seconds.Int64()
	if err != nil || remaining < 0 || remaining > 30 {
		t.Fatalf("grace seconds = %s, want 0–30", seconds)
	}
	fields["grace_remaining_seconds"] = "<integer-in-grace-window>"
	wire.record("live_during_drain", request("/api/live"), http.StatusOK)
	wire.assertGolden("root_http_probes_contract.json")
}

func TestRootDoctorArtifactHTTPContract(t *testing.T) {
	plugintest.Requires(t, "artifact")
	const (
		base  = "/_internal/doctor/artifact-sessions"
		local = "[::1]:43210"
		token = "doctor-artifact-contract-fixture"
	)
	t.Setenv("GRASP_DOCTOR_TOKEN", token)
	hn := newHarness(t)
	request := func(method, path, remote, bearer, cleanup string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, path, nil)
		req.RemoteAddr = remote
		if bearer != "" {
			req.Header.Set("Authorization", "Bearer "+bearer)
		}
		if cleanup != "" {
			req.Header.Set("X-Grasp-Doctor-Cleanup", cleanup)
		}
		w := httptest.NewRecorder()
		hn.r.ServeHTTP(w, req)
		return w
	}
	wire := newM4HTTPContract(t, hn)
	wire.record("create_no_auth", request(http.MethodPost, base, local, "", ""), http.StatusUnauthorized)
	wire.record("create_other_host", request(http.MethodPost, base, "192.0.2.42:1234", token, ""), http.StatusUnauthorized)
	fields := rootDiagnosticFields(t, wire.record("create", request(http.MethodPost, base, local, token, ""), http.StatusCreated))
	id := rootDiagnosticString(t, fields, "id")
	cleanup := rootDiagnosticString(t, fields, "cleanup_token")
	t.Cleanup(func() { request(http.MethodDelete, base+"/"+id, local, token, cleanup) })
	for key, prefix := range map[string]string{"id": "", "cleanup_token": "", "session_a": "doctor-a-", "session_b": "doctor-b-"} {
		value := rootDiagnosticString(t, fields, key)
		suffix, ok := strings.CutPrefix(value, prefix)
		if _, err := uuid.Parse(suffix); !ok || err != nil {
			t.Fatalf("%s has unexpected UUID format", key)
		}
		fields[key] = prefix + "<uuid>"
	}
	if rootDiagnosticString(t, fields, "token_a") == rootDiagnosticString(t, fields, "token_b") {
		t.Fatal("diagnostic namespaces share an MCP credential")
	}
	for _, key := range []string{"token_a", "token_b"} {
		raw, err := hex.DecodeString(rootDiagnosticString(t, fields, key))
		if err != nil || len(raw) != 16 {
			t.Fatalf("%s has unexpected MCP token format", key)
		}
		fields[key] = "<mcp-token>"
	}
	destroy := base + "/" + id
	wire.record("delete_no_auth", request(http.MethodDelete, destroy, local, "", cleanup), http.StatusUnauthorized)
	wire.record("delete_no_cleanup", request(http.MethodDelete, destroy, local, token, ""), http.StatusNotFound)
	wire.record("delete_wrong_cleanup", request(http.MethodDelete, destroy, local, token, "wrong-cleanup"), http.StatusNotFound)
	w := request(http.MethodDelete, destroy, local, token, cleanup)
	if w.Code != http.StatusNoContent || w.Body.Len() != 0 || w.Header().Get("Content-Type") != "" || w.Header().Get("Cache-Control") != "" {
		t.Fatalf("delete = %d %s headers=%v", w.Code, w.Body, w.Header())
	}
	wire.record("delete_repeated", request(http.MethodDelete, destroy, local, token, cleanup), http.StatusNotFound)
	hn.h.Arts = nil
	wire.record("create_unavailable", request(http.MethodPost, base, local, token, ""), http.StatusServiceUnavailable)
	wire.record("delete_unavailable", request(http.MethodDelete, destroy, local, token, cleanup), http.StatusServiceUnavailable)
	wire.assertGolden("root_doctor_artifact_http_contract.json")
}

func TestRootInstallationMaintenanceHTTPContract(t *testing.T) {
	hn := newHarness(t)
	wire := newM4HTTPContract(t, hn)
	const path = "/api/installation/maintenance"
	for _, method := range []string{http.MethodGet, http.MethodPost} {
		wire.request(method+"_non_admin", method, path, nil, http.StatusForbidden)
	}
	enableAdmin(t, hn.db)
	for _, method := range []string{http.MethodGet, http.MethodPost} {
		wire.request(method+"_unavailable", method, path, nil, http.StatusServiceUnavailable)
	}
	calls := 0
	hn.h.Maintenance = func(_ context.Context, begin bool) (map[string]any, error) {
		calls++
		if begin != (calls == 2) {
			t.Fatalf("call %d begin = %t", calls, begin)
		}
		if !begin {
			return map[string]any{"safeToStop": false, "chatThreads": 1}, nil
		}
		return map[string]any{"safeToStop": false, "chatThreads": 1}, errors.New("draining")
	}
	wire.request("status", http.MethodGet, path, nil, http.StatusOK)
	wire.request("request_blocked", http.MethodPost, path, nil, http.StatusConflict)
	if calls != 2 {
		t.Fatalf("maintenance calls = %d", calls)
	}
	wire.assertGolden("root_installation_maintenance_http_contract.json")
}

func TestRootInstallationMaintenancePassthroughHTTPContract(t *testing.T) {
	hn := newHarness(t)
	wire := newM4HTTPContract(t, hn)
	const path = "/api/installation/maintenance"
	for _, method := range []string{http.MethodGet, http.MethodPost} {
		w := httptest.NewRecorder()
		hn.r.ServeHTTP(w, httptest.NewRequest(method, path, nil))
		wire.record(method+"_anonymous", w, http.StatusUnauthorized)
	}

	enableAdmin(t, hn.db)
	hn.h.Shutdown = lifecycle.NewCoordinator(30 * time.Second)
	hn.shutdownCoordinator().BeginDraining()
	hn.h.Maintenance = func(_ context.Context, begin bool) (map[string]any, error) {
		if !begin {
			return nil, nil
		}
		return map[string]any{
			"draining":          true,
			"pendingTasks":      0,
			"conversationTurns": 0,
			"safeToStop":        true,
			"extension":         map[string]any{"state": nil},
		}, nil
	}
	wire.request("read_null_status", http.MethodGet, path, nil, http.StatusOK)
	wire.request("begin_during_drain", http.MethodPost, path, nil, http.StatusOK)

	hn.h.Maintenance = func(context.Context, bool) (map[string]any, error) {
		return nil, errors.New("blocked")
	}
	wire.request("conflict_null_status", http.MethodPost, path, nil, http.StatusConflict)
	wire.assertGolden("root_installation_maintenance_passthrough_http_contract.json")
}

func rootDiagnosticFields(t *testing.T, body any) map[string]any {
	t.Helper()
	fields, ok := body.(map[string]any)
	if !ok {
		t.Fatalf("expected JSON object, got %#v", body)
	}
	return fields
}

func rootDiagnosticString(t *testing.T, fields map[string]any, key string) string {
	t.Helper()
	value, ok := fields[key].(string)
	if !ok || value == "" {
		t.Fatalf("expected a nonempty string for %s", key)
	}
	return value
}
