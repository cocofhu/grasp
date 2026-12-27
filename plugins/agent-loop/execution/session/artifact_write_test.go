package session

import (
	"context"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"gorm.io/gorm"

	"github.com/cocofhu/grasp/internal/plugintest"
	grantsapi "github.com/cocofhu/grasp/plugins/agent/api/grants"
	turnqueueschema "github.com/cocofhu/grasp/plugins/conversation/queue/schema"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/attachments"
	mcp "github.com/cocofhu/grasp/plugins/mcp/host"
	"github.com/cocofhu/grasp/plugins/mcp/host/mcptest"
	"github.com/cocofhu/grasp/plugins/mcp/toolregtest"
	sandboxschema "github.com/cocofhu/grasp/plugins/sandbox/records/schema"
	"github.com/cocofhu/grasp/plugins/storage/database"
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

func sessionArtifactWriter(t *testing.T, s *Service, id string) (*attachments.Capabilities, func(any, any, string) string) {
	t.Helper()
	out := sessionArtifacts(t, s)
	h := mcp.NewTransport()
	t.Cleanup(h.Stop)
	tools := h.ToolInputs()
	toolregtest.SetArtifacts(&tools, out.Service, out.Delivery)
	if err := h.InstallTools(tools); err != nil {
		t.Fatal(err)
	}
	token := mcp.NewToken()
	if err := h.BindPlatform(func(ctx context.Context, session, bearer string) (context.Context, *grantsapi.AgentCapabilities, error) {
		if session != id || bearer != token {
			return ctx, nil, mcp.ErrUnauthorized
		}
		return ctx, &grantsapi.AgentCapabilities{Tools: []string{"register_artifact"}}, nil
	}); err != nil {
		t.Fatal(err)
	}
	return out, func(name, op any, body string) string {
		r := mcptest.RegistrationRequest(t, id, token, name, op, []byte(body))
		w := httptest.NewRecorder()
		h.ServeSessionHTTP(w, r.WithContext(mcp.RunnerContext(r.Context())), id, token)
		if w.Code != 200 {
			t.Fatalf("HTTP %d: %s", w.Code, w.Body)
		}
		return w.Body.String()
	}
}

func TestCurrentTurnUsesRegistrationTransaction(t *testing.T) {
	g := newGateChat(true)
	defer g.release()
	s, id := startSteerOn(t, turnFixture(t, 3, t.TempDir()), g)
	if _, err := s.SendWithReferences(id, "alice", "report", nil, nil); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "chat started", g.started)
	active, err := s.CurrentConversationTurn(t.Context(), id)
	if err != nil {
		t.Fatal(err)
	}
	// A second connection blocks on SQLite and sees stale ownership on PostgreSQL.
	check := func(t *testing.T, revoke func(*gorm.DB) *gorm.DB) {
		t.Helper()
		ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
		defer cancel()
		tx := s.db.WithContext(ctx).Begin()
		if tx.Error != nil {
			t.Fatal(tx.Error)
		}
		defer tx.Rollback()
		ctx = database.WithTx(ctx, tx)
		if got, err := s.CurrentConversationTurn(ctx, id); err != nil || got != active {
			t.Fatalf("transaction lost the active turn: %+v, %v", got, err)
		}
		if result := revoke(tx); result.Error != nil || result.RowsAffected != 1 {
			t.Fatalf("revoke ownership: %d rows, %v", result.RowsAffected, result.Error)
		}
		if _, err := s.CurrentConversationTurn(ctx, id); err == nil || ctx.Err() != nil {
			t.Fatalf("expected immediate rejection of revoked turn, got %v (context %v)", err, ctx.Err())
		}
	}
	t.Run("sandbox owner", func(t *testing.T) {
		check(t, func(tx *gorm.DB) *gorm.DB {
			return tx.Model(&sandboxschema.Sandbox{}).Where("id = ?", active.SandboxID).UpdateColumn("project_owner", "bob")
		})
	})
	t.Run("execution lease", func(t *testing.T) {
		check(t, func(tx *gorm.DB) *gorm.DB {
			return tx.Model(&turnqueueschema.ChatExecution{}).Where("session_id = ?", id).UpdateColumn("expires_at", 0)
		})
	})
	if got, err := s.CurrentConversationTurn(t.Context(), id); err != nil || got != active {
		t.Fatalf("rollback lost the active turn: %+v, %v", got, err)
	}
	g.release()
	waitFor(t, "drained", s.findQueue(id).Idle)
}

func TestArtifactWritesTrackConversationTurns(t *testing.T) {
	plugintest.Requires(t, "artifact")
	g := newGateChat(true)
	defer g.release()
	s, id := startSteerOn(t, turnFixture(t, 3, t.TempDir()), g)
	out, write := sessionArtifactWriter(t, s, id)
	if resp := write("report.txt", "before", "no turn"); !strings.Contains(resp, `"isError":true`) {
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
			if resp := write("report.txt", "repeat", "demo"); !strings.Contains(resp, `"isError":false`) {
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
	for _, args := range [][2]any{{"report.txt", nil}, {"report.txt", false}, {"report.txt", 123}, {"report.txt", " "}, {false, "op"}, {"../report.txt", "op"}, {"report.txt", "original"}} {
		if resp := write("report.txt", "original", "original"); !strings.Contains(resp, `"isError":false`) {
			t.Fatal(resp)
		}
		res := write(args[0], args[1], "replacement")
		row, ok, err := out.Service.GetRecord(t.Context(), id, "report.txt")
		if err != nil || !ok {
			t.Fatal(err)
		}
		if !strings.Contains(res, `"isError":true`) || row.Content != "original" || row.Revision != 1 {
			t.Errorf("args=%v response=%s saved=%q revision=%d", args, res, row.Content, row.Revision)
		}
	}
	if resp := write("report.txt", "empty", ""); !strings.Contains(resp, `"isError":false`) {
		t.Fatal(resp)
	}
	row, ok, err := out.Service.GetRecord(t.Context(), id, "report.txt")
	if err != nil || !ok || row.Content != "" || row.Revision != 2 {
		t.Fatalf("empty text should be saved: %+v %v", row, err)
	}
	g.release()
	waitFor(t, "drained", s.findQueue(id).Idle)
}
