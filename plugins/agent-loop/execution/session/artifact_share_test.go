package session

import (
	"context"
	"fmt"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/cocofhu/grasp/internal/plugintest"
	conversationopsapi "github.com/cocofhu/grasp/plugins/agent-loop/execution/api"
	grantsapi "github.com/cocofhu/grasp/plugins/agent/api/grants"
	mcp "github.com/cocofhu/grasp/plugins/mcp/host"
	"github.com/cocofhu/grasp/plugins/mcp/toolregtest"
)

// Use the live queue and the Runner transport. The service must recheck the
// creating Chat under the session lock without acquiring a second connection.
func TestRunnerSharesRegisteredVersion(t *testing.T) {
	plugintest.Requires(t, "artifact")
	g := newGateChat(true)
	defer g.release()
	s, id := startSteerOn(t, turnFixture(t, 3, t.TempDir()), g)
	owner, err := s.Require(id, "alice")
	if err != nil {
		t.Fatal(err)
	}
	target, err := s.Create(t.Context(), "alice", conversationopsapi.CreateInput{ProjectID: owner.ProjectID, AgentName: "agentA"})
	if err != nil {
		t.Fatal(err)
	}
	out, write := sessionArtifactWriter(t, s, id)
	if _, err := s.SendWithReferences(id, "alice", "report", nil, nil); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "chat started", g.started)
	for _, text := range []string{"one", "two", "three"} {
		if resp := write("report.txt", text, text); !strings.Contains(resp, `"isError":false`) {
			t.Fatal(resp)
		}
	}
	file, ok, err := out.Service.GetRecord(t.Context(), id, "report.txt")
	if err != nil || !ok || file.Revision != 3 {
		t.Fatalf("registration %+v: %v", file, err)
	}
	h := mcp.NewTransport()
	defer h.Stop()
	inputs := h.ToolInputs()
	toolregtest.SetArtifacts(&inputs, out.Service, out.Delivery)
	if err := h.InstallTools(inputs); err != nil {
		t.Fatal(err)
	}
	token := fixtureBearer(owner.ChatID)
	caps := &grantsapi.AgentCapabilities{}
	if err := h.BindPlatform(func(ctx context.Context, session, bearer string) (context.Context, *grantsapi.AgentCapabilities, error) {
		if session != id || bearer != token {
			return ctx, nil, mcp.ErrUnauthorized
		}
		return ctx, caps, nil
	}); err != nil {
		t.Fatal(err)
	}
	call := func(revoke, success, visible bool) {
		t.Helper()
		body := fmt.Sprintf(`{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"share_artifact","arguments":{"artifact_id":%q,"revision":2,"target_session_id":%q,"revoke":%t}}}`, file.ID, target.ID, revoke)
		req := httptest.NewRequest("POST", "/mcp/sessions/"+id, strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		h.ServeSessionHTTP(w, req.WithContext(mcp.RunnerContext(req.Context())), id, token)
		if w.Code != 200 || !strings.Contains(w.Body.String(), fmt.Sprintf(`"isError":%t`, !success)) {
			t.Fatalf("HTTP %d: %s", w.Code, w.Body)
		}
		rows, err := out.Service.List(t.Context(), target.ID)
		if err != nil || !visible && len(rows) != 0 || visible && (len(rows) != 1 || rows[0].Revision != 2 || !rows[0].Shared) {
			t.Fatalf("target list %+v: %v", rows, err)
		}
	}
	call(false, false, false)
	caps.Tools = []string{grantsapi.ToolShareArtifact}
	call(false, true, true)
	caps.Tools = nil
	call(true, false, true)
	caps.Tools = []string{grantsapi.ToolShareArtifact}
	call(true, true, false)
	g.release()
	waitFor(t, "drained", s.findQueue(id).Idle)
	call(false, false, false)
}
