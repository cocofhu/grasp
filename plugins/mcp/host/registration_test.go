package mcp

import (
	"context"
	"encoding/base64"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/cocofhu/grasp/internal/plugintest"
	grantsapi "github.com/cocofhu/grasp/plugins/agent/api/grants"
)

func TestRegistrationStreamRequiresRunnerAndGrant(t *testing.T) {
	plugintest.Requires(t, "artifact")
	files := &testFileTools{}
	h := newFileHost(&memStore{}, files)
	defer h.Stop()
	caps := &grantsapi.AgentCapabilities{Tools: []string{"register_artifact", "read_artifact", "send_artifact"}}
	if err := h.BindPlatform(func(ctx context.Context, id, token string) (context.Context, *grantsapi.AgentCapabilities, error) {
		if id != "current" || token != "bound-turn" {
			return ctx, nil, ErrUnauthorized
		}
		return ctx, caps, nil
	}); err != nil {
		t.Fatal(err)
	}
	request := func(name string) *http.Request {
		meta := fmt.Sprintf(`{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":%q,"arguments":{"name":"report.pdf","operation_id":"A","sha256":%q}}}`, name, strings.Repeat("a", 64))
		r := httptest.NewRequest("POST", "/mcp/sessions/current", strings.NewReader("contents"))
		r.Header.Set("X-Grasp-Artifact", base64.RawURLEncoding.EncodeToString([]byte(meta)))
		r.Header.Set("Content-Type", "application/octet-stream")
		return r
	}
	check := func(r *http.Request, id, token string, private bool, code int, want string) {
		t.Helper()
		files.called = ""
		if private {
			r = r.WithContext(RunnerContext(r.Context()))
		}
		w := httptest.NewRecorder()
		h.ServeSessionHTTP(w, r, id, token)
		if w.Code != code || files.called != want || (code == 200 && strings.Contains(w.Body.String(), `"isError":false`) != (want != "")) {
			t.Fatalf("status=%d body=%s call=%s", w.Code, w.Body, files.called)
		}
	}
	const name = "register_artifact"
	check(request(name), "current", "bound-turn", false, 400, "")
	check(request(name), "sibling", "bound-turn", true, 401, "")
	check(request(name), "current", "revoked", true, 401, "")
	check(request("read_artifact"), "current", "bound-turn", true, 200, "")
	for _, breakHeader := range []func(*http.Request){
		func(r *http.Request) { r.Header.Add("X-Grasp-Artifact", "extra") },
		func(r *http.Request) { r.Header.Set("X-Grasp-Artifact", "!") },
		func(r *http.Request) { r.ContentLength = -1 },
	} {
		r := request(name)
		breakHeader(r)
		check(r, "current", "bound-turn", true, 400, "")
	}
	check(request(name), "current", "bound-turn", true, 200, "register")
	check(request("send_artifact"), "current", "bound-turn", false, 400, "")
	check(request("send_artifact"), "sibling", "bound-turn", true, 401, "")
	caps.Tools = []string{"send_artifact"}
	check(request("send_artifact"), "current", "bound-turn", true, 200, "send")
	check(request(name), "current", "bound-turn", true, 200, "")
	caps.Tools = nil
	check(request("send_artifact"), "current", "bound-turn", true, 200, "")
	check(request(name), "current", "bound-turn", true, 200, "")
}
