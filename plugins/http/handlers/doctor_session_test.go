package handlers_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/cocofhu/grasp/internal/plugintest"
	"github.com/cocofhu/grasp/plugins/agent/api/grants"
)

func TestDoctorUsesScopedSessionMCP(t *testing.T) {
	plugintest.Requires(t, "artifact")
	const key = "doctor-local"
	t.Setenv("GRASP_DOCTOR_TOKEN", key)
	h := newHarness(t)
	if err := h.host.SetSessionSource(func(id string) (*grants.AgentCapabilities, bool) {
		return &grants.AgentCapabilities{Tools: []string{"workspace_create"}}, true
	}); err != nil {
		t.Fatal(err)
	}
	request := func(method, path, token, cleanup, body string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, path, strings.NewReader(body))
		req.RemoteAddr = "127.0.0.1:1234"
		req.Header.Set("Authorization", "Bearer "+token)
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("X-Grasp-Doctor-Cleanup", cleanup)
		w := httptest.NewRecorder()
		h.r.ServeHTTP(w, req)
		return w
	}
	const endpoint = "/_internal/doctor/artifact-sessions"
	w := request(http.MethodPost, endpoint, key, "", "")
	var s map[string]string
	if w.Code != http.StatusCreated || json.Unmarshal(w.Body.Bytes(), &s) != nil {
		t.Fatal(w.Code)
	}
	// An ordinary owner cannot take over a diagnostic scope after cleanup.
	h.host.AddScopeSource(func(id string) (string, bool, bool) {
		return s["token_a"], true, id == s["session_a"]
	})
	probe := `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"get_artifact","arguments":{"artifact_id":"` + w.Header().Get("X-Grasp-Doctor-Artifact") + `","revision":1}}}`
	read := `{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"get_artifact","arguments":{"artifact_id":"` + w.Header().Get("X-Grasp-Doctor-Artifact") + `","revision":1}}}`
	a, b := "/mcp/sessions/"+s["session_a"], "/mcp/sessions/"+s["session_b"]
	for _, tc := range []struct {
		url, token, body string
		status           int
		want             string
	}{
		{a, s["token_a"], strings.Replace(probe, "get_artifact", "register_artifact", 1), 200, `"isError":true`},
		{a, s["token_a"], read, 200, "475a9cf7d564d4641a1aab461f890121c8403cb1d25533d69d31233d4e73b680"},
		{b, s["token_a"], read, 401, ""},
		{b, s["token_b"], read, 200, `"isError":true`},
		{"/mcp/sessions/doctor-fake", s["token_a"], read, 401, ""},
		{a, s["token_a"], strings.Replace(probe, "get_artifact", "workspace_create", 1), 200, `"isError":true`},
	} {
		r := request(http.MethodPost, tc.url, tc.token, "", tc.body)
		if r.Code != tc.status || !strings.Contains(r.Body.String(), tc.want) {
			t.Errorf("session MCP status=%d body=%s", r.Code, r.Body)
		}
	}
	if request(http.MethodDelete, endpoint+"/"+s["id"], key, s["cleanup_token"], "").Code != http.StatusNoContent ||
		h.host.ActiveCaps(s["session_a"]) != nil ||
		request(http.MethodPost, a, s["token_a"], "", read).Code != http.StatusUnauthorized {
		t.Fatal("doctor session retained access after cleanup")
	}
}

// Two mounts share the same namespace, including revocation and cleanup.
func TestDoctorSessionInstallation(t *testing.T) {
	plugintest.Requires(t, "artifact")
	const key = "doctor-local"
	t.Setenv("GRASP_DOCTOR_TOKEN", key)
	h := newHarness(t)
	second := h.routes.Router(h.h, nil)
	request := func(r http.Handler, method, path, token, cleanup, body string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, path, strings.NewReader(body))
		req.RemoteAddr = "127.0.0.1:1234"
		req.Header.Set("Authorization", "Bearer "+token)
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("X-Grasp-Doctor-Cleanup", cleanup)
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)
		return w
	}
	const endpoint = "/_internal/doctor/artifact-sessions"
	create := func(r http.Handler) map[string]string {
		w := request(r, http.MethodPost, endpoint, key, "", "")
		var s map[string]string
		if w.Code != http.StatusCreated || json.Unmarshal(w.Body.Bytes(), &s) != nil {
			t.Fatal(w.Code)
		}
		s["artifact"] = w.Header().Get("X-Grasp-Doctor-Artifact")
		return s
	}
	a, b := create(h.r), create(second)
	for _, s := range []map[string]string{a, b} {
		probe := `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"get_artifact","arguments":{"artifact_id":"` + s["artifact"] + `","revision":1}}}`
		w := request(second, http.MethodPost, "/mcp/sessions/"+s["session_a"], s["token_a"], "", probe)
		if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), "475a9cf7d564d4641a1aab461f890121c8403cb1d25533d69d31233d4e73b680") {
			t.Fatalf("probe failed with %d: %s", w.Code, w.Body.String())
		}
	}
	if w := request(h.r, http.MethodDelete, endpoint+"/"+b["id"], key, b["cleanup_token"], ""); w.Code != http.StatusNoContent {
		t.Fatal(w.Code)
	}
	if h.host.ActiveCaps(b["session_a"]) != nil || h.host.ActiveCaps(a["session_a"]) == nil {
		t.Fatal("cleanup affected the wrong scope")
	}
	h.host.Stop()
	if h.host.ActiveCaps(a["session_a"]) != nil {
		t.Fatal("scope still live after shutdown")
	}
	if _, ok, err := h.artifacts.GetRecord(t.Context(), a["session_a"], "probe.txt"); err != nil || ok {
		t.Fatalf("cleanup: found=%v err=%v", ok, err)
	}
	if w := request(second, http.MethodPost, endpoint, key, "", ""); w.Code != http.StatusServiceUnavailable {
		t.Fatal(w.Code)
	}
}
