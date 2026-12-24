package handlers_test

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	apperr "github.com/cocofhu/grasp/kernel/errors"
	agentcodes "github.com/cocofhu/grasp/plugins/agent/api/errcodes"
	agentapi "github.com/cocofhu/grasp/plugins/agent/catalog/api"
	"github.com/cocofhu/grasp/plugins/agent/catalog/api/clicatalog"
	auth "github.com/cocofhu/grasp/plugins/identity/accounts/httpapi"
)

func TestAgentZIPUploadBudget(t *testing.T) {
	hn := newHarness(t)
	req := httptest.NewRequest(http.MethodPost, "/api/agents/import", limitedZIPRequest{})
	req.AddCookie(&http.Cookie{Name: auth.CookieName, Value: hn.cookie})
	req.Header.Set("Content-Type", "multipart/form-data; boundary=test-agent-limit")
	res := httptest.NewRecorder()
	hn.r.ServeHTTP(res, req)
	var body struct{ Code apperr.Code }
	if err := json.Unmarshal(res.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if res.Code != http.StatusRequestEntityTooLarge || body.Code != agentcodes.AgentZIPBudgetExceeded {
		t.Fatalf("import returned %d %q, want %d %q", res.Code, body.Code, http.StatusRequestEntityTooLarge, agentcodes.AgentZIPBudgetExceeded)
	}
}

type limitedZIPRequest struct{}

func (limitedZIPRequest) Read([]byte) (int, error) {
	return 0, &http.MaxBytesError{Limit: 1}
}

func TestAgentZIPMetadataBudgetHTTP(t *testing.T) {
	hn := newHarness(t)
	const existing = "budget-existing"
	if err := hn.agents.Save(agentapi.Agent{Name: existing, AcpBackend: clicatalog.BackendCursor}); err != nil {
		t.Fatal(err)
	}
	var buf bytes.Buffer
	archive := zip.NewWriter(&buf)
	entry, err := archive.Create("agent.json")
	if err != nil {
		t.Fatal(err)
	}
	const meta = `{"schemaVersion":1,"name":"source","acpBackend":"claude_code"}`
	if _, err := entry.Write([]byte(meta + strings.Repeat(" ", (2<<20)+1-len(meta)))); err != nil {
		t.Fatal(err)
	}
	if err := archive.Close(); err != nil {
		t.Fatal(err)
	}

	for _, tc := range []struct{ target, mode string }{{"budget-new", "create"}, {existing, "overwrite"}} {
		fields := map[string]string{"targetName": tc.target, "mode": tc.mode}
		w := postMultipart(t, hn, "/api/agents/import", fields, buf.Bytes())
		var body struct{ Code apperr.Code }
		if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
			t.Fatal(err)
		}
		if w.Code != http.StatusRequestEntityTooLarge || body.Code != agentcodes.AgentZIPBudgetExceeded {
			t.Errorf("mode %q returned %d %q", tc.mode, w.Code, body.Code)
		}
	}
	if hn.h.Agents.Exists("budget-new") {
		t.Fatal("rejected ZIP created an agent")
	}
	if got, ok, err := hn.h.Agents.Lookup(existing); err != nil || !ok || got.AcpBackend != clicatalog.BackendCursor {
		t.Fatal("rejected ZIP changed the existing agent")
	}
}
