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
	h.host.SetSessionSource(func(id string) (*grants.AgentCapabilities, bool) {
		return &grants.AgentCapabilities{Tools: []string{"workspace_create"}}, true
	})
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
	const write = `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"write_artifact","arguments":{"name":"probe.txt","kind":"text","content":"test-ok"}}}`
	const read = `{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"read_artifact","arguments":{"name":"probe.txt"}}}`
	a, b := "/mcp/sessions/"+s["session_a"], "/mcp/sessions/"+s["session_b"]
	for _, tc := range []struct {
		url, token, body string
		status           int
		want             string
	}{
		{a, s["token_a"], write, 200, "ok: wrote"},
		{a, s["token_a"], read, 200, "test-ok"},
		{b, s["token_a"], read, 401, ""},
		{b, s["token_b"], read, 200, `"isError":true`},
		{"/mcp/sessions/doctor-fake", s["token_a"], read, 401, ""},
		{a, s["token_a"], strings.Replace(write, "write_artifact", "workspace_create", 1), 200, `"isError":true`},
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
