package session

import (
	"context"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/cocofhu/grasp/internal/plugintest"
	grantsapi "github.com/cocofhu/grasp/plugins/agent/api/grants"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/attachments"
	mcp "github.com/cocofhu/grasp/plugins/mcp/host"
	"github.com/cocofhu/grasp/plugins/mcp/host/mcptest"
	"github.com/cocofhu/grasp/plugins/mcp/toolregtest"
)

type deliveryProject struct{ *Service }

func (p deliveryProject) RequireTool(ctx context.Context, id, token, name string) error {
	return p.requireTool(ctx, id, token, name)
}

func (deliveryProject) ActiveWorkspace(context.Context, string) (attachments.Workspace, bool) {
	return attachments.Workspace{}, false
}

func sessionArtifacts(t *testing.T, s *Service) *attachments.Capabilities {
	t.Helper()
	var in plugintest.NodeInputs
	in.UseProject(deliveryProject{s})
	return plugintest.AssembleWithNodeInputs(t, s.db, in).Artifacts
}

func sessionArtifactWriter(t *testing.T, s *Service, id string) (*attachments.Capabilities, func(args string) string) {
	t.Helper()
	out := sessionArtifacts(t, s)
	h := mcp.NewTransport()
	tools := h.ToolInputs()
	toolregtest.SetArtifacts(&tools, out.Service, out.Delivery)
	if err := h.InstallTools(tools); err != nil {
		t.Fatal(err)
	}
	token := mcptest.Grant(h, id)
	t.Cleanup(func() { mcptest.End(h, id) })
	h.SetActiveSession(id, &grantsapi.AgentCapabilities{Tools: []string{"write_artifact"}})
	return out, func(args string) string {
		r := httptest.NewRequest("POST", "/mcp/sessions/"+id, strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"write_artifact","arguments":`+args+`}}`))
		w := httptest.NewRecorder()
		h.ServeSessionHTTP(w, r, id, token)
		if w.Code != 200 {
			t.Fatalf("HTTP %d: %s", w.Code, w.Body.String())
		}
		return w.Body.String()
	}
}

func TestArtifactWritesTrackConversationTurns(t *testing.T) {
	plugintest.Requires(t, "artifact")
	g := newGateChat(true)
	defer g.release()
	s, id := startSteerOn(t, turnFixture(t, 3, t.TempDir()), g)
	out, write := sessionArtifactWriter(t, s, id)
	if resp := write(`{"name":"report.txt","content":"no turn"}`); !strings.Contains(resp, `"isError":true`) {
		t.Fatal("accepted write before any turn", resp)
	}
	var previous string
	for i := 1; i <= 2; i++ {
		if i == 2 {
			g = newGateChat(true)
			defer g.release()
			s.SetChatterForTest(g)
		}
		if _, err := s.SendWithReferences(id, "alice", "report", nil, nil); err != nil {
			t.Fatal(err)
		}
		waitFor(t, "chat started", g.started)
		turn, err := s.CurrentConversationTurn(t.Context(), id)
		if err != nil || turn.TurnID == "" || turn.TurnID == previous {
			t.Fatal(err, turn.TurnID)
		}
		previous = turn.TurnID
		for range 2 {
			if resp := write(`{"name":"report.txt","kind":"text","content":"demo"}`); !strings.Contains(resp, "ok: wrote") {
				t.Fatal(resp)
			}
		}
		row, ok, err := out.Service.GetRecord(t.Context(), id, "report.txt")
		if err != nil || !ok {
			t.Fatal(err)
		}
		var saved string
		if err := s.db.Table("artifacts").Where("id = ?", row.ID).Pluck("turn_id", &saved).Error; err != nil {
			t.Fatal(err)
		}
		t.Logf("round %d active=%q stored=%q revision=%d", i, turn.TurnID, saved, row.Revision)
		if saved != turn.TurnID || row.Revision != i {
			t.Errorf("turn %d expects its own revision %d", i, i)
		}
		g.release()
		waitFor(t, "drained", s.findQueue(id).Idle)
	}
}

func TestInvalidArtifactWritesLeaveLastVersionIntact(t *testing.T) {
	plugintest.Requires(t, "artifact")
	g := newGateChat(true)
	defer g.release()
	s, id := startSteerOn(t, turnFixture(t, 3, t.TempDir()), g)
	out, write := sessionArtifactWriter(t, s, id)
	if _, err := s.SendWithReferences(id, "alice", "report", nil, nil); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "chat started", g.started)
	for _, args := range []string{`{"name":"report.txt"}`, `{"name":"report.txt","content":null}`, `{"name":"report.txt","content":{"title":"demo"}}`, `{"name":"report.txt","content":123}`, `{"name":"report.txt","content":"valid","kind":null}`, `{"name":false,"content":"valid"}`} {
		if resp := write(`{"name":"report.txt","kind":"text","content":"original"}`); !strings.Contains(resp, "ok: wrote") {
			t.Fatal(resp)
		}
		res := write(args)
		row, ok, err := out.Service.GetRecord(t.Context(), id, "report.txt")
		if err != nil || !ok {
			t.Fatal(err)
		}
		if !strings.Contains(res, `"isError":true`) || row.Content != "original" || row.Revision != 1 {
			t.Errorf("args=%s response=%s saved=%q revision=%d", args, res, row.Content, row.Revision)
		}
	}
	if resp := write(`{"name":"report.txt","content":""}`); !strings.Contains(resp, "ok: wrote") {
		t.Fatal(resp)
	}
	row, ok, err := out.Service.GetRecord(t.Context(), id, "report.txt")
	if err != nil || !ok || row.Content != "" || row.Revision != 2 {
		t.Fatalf("empty text should be saved: %+v %v", row, err)
	}
	g.release()
	waitFor(t, "drained", s.findQueue(id).Idle)
}
