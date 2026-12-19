package session

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"sync"
	"testing"
	"time"

	agentapi "github.com/cocofhu/grasp/internal/agentcatalog/api"
	"github.com/cocofhu/grasp/internal/apperr"
	artifactapi "github.com/cocofhu/grasp/internal/artifact/api"
	"github.com/cocofhu/grasp/internal/chatsession"
	"github.com/cocofhu/grasp/internal/models"
	sandbox "github.com/cocofhu/grasp/internal/sandboxgw"
	"github.com/cocofhu/grasp/internal/sandboxops"
	"github.com/cocofhu/grasp/internal/solo"
	soloapi "github.com/cocofhu/grasp/internal/solo/api"
)

// The observer cannot start a prompt. Holding the bridge open lets the test
// inspect the scope that tools and preview see between replay and completion.
type recoveringGuest struct {
	sandboxops.ProjectRuntime
	entered chan string
	proceed chan struct{}
	result  error
}

func (g *recoveringGuest) ResumeTurn(ctx context.Context, row soloapi.ChatBinding, _ agentapi.Agent, turnID string, _ *models.ChatExecution, on func(json.RawMessage)) (*models.TokenUsage, models.TokenUsageByModel, error) {
	if g.result == nil {
		on(soloChunk("g-"+turnID, "agent_message_chunk", "recovered"))
	}
	g.entered <- row.ChatID + "/" + turnID
	select {
	case <-ctx.Done():
		return nil, nil, ctx.Err()
	case <-g.proceed:
		return nil, nil, g.result
	}
}

func savedGuestOperation(t *testing.T, result error, reset string) (*SoloService, models.SoloSession, *recoveringGuest) {
	t.Helper()
	old, sbx, _, db := newSoloFixture(t, 0, 3)
	guest := models.Sandbox{Name: "shared", ProjectID: new("project"), ProjectOwner: "alice", Status: models.SandboxStatusRunning, Purpose: models.SandboxPurposeSolo}
	if err := db.Create(&guest).Error; err != nil {
		t.Fatal(err)
	}
	row := models.SoloSession{ID: "recovery", AgentName: "agentA", UserID: "alice", ProjectID: "project", SpaceID: "root", ContextID: "current", ContextResetPending: reset,
		SandboxID: guest.ID, ChatID: "chat", ToolToken: "authorization", Status: models.SoloStatusRunning,
		AppliedModelSet: true, AppliedConfigurationID: "sandbox-fixture", CurrentConfigurationID: "sandbox-fixture",
		AppliedReasoningEffort: "high", CurrentReasoningEffort: "low"}
	if err := db.Create(&row).Error; err != nil {
		t.Fatal(err)
	}
	const turnID = "request"
	payload, err := json.Marshal(&soloTurn{ID: turnID, Text: "prepare report"})
	if err != nil {
		t.Fatal(err)
	}
	if err := old.runtime.PendingStore().Save(soloPendingSurface, row.ID, []chatsession.PendingTurn{{ID: turnID, Started: true, Payload: payload}}); err != nil {
		t.Fatal(err)
	}
	if _, err := old.SaveUserMessage(row.ID, solo.UserTurn{ID: turnID, Text: "prepare report"}, time.Now(), nil); err != nil {
		t.Fatal(err)
	}
	file := artifactapi.Attachment{ArtifactID: "report", Name: "report.pdf", Revision: 7}
	if err := solo.NewFileDeliveryReplies(db).AppendDeliveryToReply(t.Context(), row.ID, turnID, row.ContextID, file); err != nil {
		t.Fatal(err)
	}
	g := &recoveringGuest{ProjectRuntime: sbx, entered: make(chan string, 1), proceed: make(chan struct{}), result: result}
	restarted := NewSoloService(db, old.sbx, old.agents, old.repositories)
	restarted.SetProjects(old.projects, g)
	return restarted, row, g
}

func TestRecoveredGuestOperation(t *testing.T) {
	t.Run("live", func(t *testing.T) { checkRecoveredGuest(t, nil) })
	t.Run("lost", func(t *testing.T) { checkRecoveredGuest(t, sandbox.ErrTurnUnavailable) })
}

func TestCancelRetainsGuestOperationUntilReconnected(t *testing.T) {
	s, row, g := savedGuestOperation(t, nil, "")
	defer close(g.proceed)
	var problem *apperr.Error
	if err := s.Cancel(row.ID, row.UserID); !errors.As(err, &problem) || problem.Code != apperr.SessionRecovering || problem.Status != http.StatusServiceUnavailable {
		t.Fatalf("expected a retryable recovery error, got %v", err)
	}
	if pending, started := pendingTurnCount(t, s, row.ID); pending != 1 || started != 1 {
		t.Fatalf("lost the guest operation: %d %d", pending, started)
	}
	s.RestoreQueuedTurns()
	select {
	case key := <-g.entered:
		if key != "chat/request" {
			t.Fatal(key)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("did not reattach")
	}
	if err := s.Cancel(row.ID, row.UserID); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "cancelled after reattach", s.findQueue(row.ID).Idle)
	if start, err := s.UnfinishedTurnStart(row.ID, "request"); err != nil || !start.IsZero() {
		t.Fatalf("guest operation was not settled: %v %v", start, err)
	}
}

func checkRecoveredGuest(t *testing.T, result error) {
	t.Helper()
	svc, row, g := savedGuestOperation(t, result, "")
	unblock := sync.OnceFunc(func() { close(g.proceed) })
	defer unblock()
	svc.RestoreQueuedTurns()
	select {
	case key := <-g.entered:
		if key != "chat/request" {
			t.Fatalf("resumed %q", key)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("never reattached to the resident chat")
	}
	checkRecoveredScope(t, svc, row, result == nil)
	unblock()
	waitFor(t, "resumed chat completion", func() bool { return svc.lookup(row.ID).sess.Ready() })
	if start, err := svc.UnfinishedTurnStart(row.ID, "request"); err != nil || !start.IsZero() {
		t.Fatalf("completed turn remained resumable: %v %v", start, err)
	}
	if _, err := svc.CurrentArtifactTurn(row.ID, models.SoloNodeID); err == nil {
		t.Fatal("completed operation accepted another delivery")
	}
	msgs, err := svc.Messages(row.ID, row.UserID)
	if err != nil || len(msgs) != 2 || msgs[0].ID != "request" || msgs[1].ID != "reply:request" {
		t.Fatalf("incorrect transcript: %d messages, %v", len(msgs), err)
	}
	reply := msgs[1]
	if len(reply.Files) != 1 || reply.Files[0].Revision != 7 {
		t.Fatalf("lost or duplicate attachment: %+v", reply.Files)
	}
	if result == nil {
		if reply.Status != models.SoloMessageStatusOK || reply.Content != "recovered" || reply.Execution == nil || reply.Execution.ReasoningEffort != row.AppliedReasoningEffort {
			t.Fatalf("recovered turn lost its execution: %+v", reply)
		}
	} else if reply.Status != models.SoloMessageStatusStopped || msgs[0].Status != models.SoloMessageStatusStopped {
		t.Fatal("missing operation not settled")
	}
}

func checkRecoveredScope(t *testing.T, svc *SoloService, row models.SoloSession, live bool) {
	t.Helper()
	turn, err := svc.CurrentArtifactTurn(row.ID, models.SoloNodeID)
	if err != nil || turn.SessionID != row.ID || turn.TurnID != "request" || turn.SandboxID != row.SandboxID || turn.ContextID != row.ContextID {
		t.Fatalf("bad recovered scope: %+v %v", turn, err)
	}
	svc.ArtifactDelivered(row.ID, models.SoloNodeID, turn, models.ArtifactAttachment{ArtifactID: "report", Revision: 7})
	if id := svc.PreviewActiveTurnID(row.ID); id != turn.TurnID {
		t.Fatalf("preview selected turn %q", id)
	}
	reply, busy := svc.previewLiveReply(row.ID)
	if !busy || (reply != nil) != live || (live && (reply.text != "recovered" || reply.id != "live:request")) {
		t.Fatalf("unexpected live reply: %+v, busy=%v", reply, busy)
	}
}

func TestArtifactsRefuseInactiveOrUnrelatedOperation(t *testing.T) {
	svc, row, _ := savedGuestOperation(t, nil, "")
	for _, scope := range []struct{ id, node string }{{row.ID, "different"}, {row.ID, models.SoloNodeID}, {"missing", models.SoloNodeID}} {
		if _, err := svc.CurrentArtifactTurn(scope.id, scope.node); err == nil {
			t.Fatalf("inactive operation %+v accepted", scope)
		}
	}
	if got := svc.previewPending(row.ID); len(got) != 0 {
		t.Errorf("preview returned a queue for an inactive session")
	}
	for _, update := range []map[string]any{{"project_id": "other"}, {"project_id": row.ProjectID, "sandbox_id": 0}, {"status": models.SoloStatusStopped}} {
		if err := svc.db.Model(&models.SoloSession{}).Where("id = ?", row.ID).Updates(update).Error; err != nil {
			t.Fatal(err)
		}
		if _, err := svc.CurrentArtifactTurn(row.ID, models.SoloNodeID); err == nil {
			t.Fatal("accepted an unattached guest")
		}
	}
}

func TestReattachedTurnConsumesOnlyItsOwnSuccessfulReset(t *testing.T) {
	for _, tc := range []struct {
		name, reset string
		replace     bool
		failure     error
		want        string
	}{
		{"new", models.ContextCommandNew, false, nil, ""},
		{"compact", models.ContextCommandCompact, false, nil, ""},
		{"failed", models.ContextCommandCompact, false, sandbox.ErrTurnUnavailable, models.ContextCommandCompact},
		{"newer compact", models.ContextCommandCompact, true, nil, models.ContextCommandCompact},
	} {
		t.Run(tc.name, func(t *testing.T) {
			svc, row, g := savedGuestOperation(t, tc.failure, tc.reset)
			resume := sync.OnceFunc(func() { close(g.proceed) })
			defer resume()
			svc.RestoreQueuedTurns()
			select {
			case <-g.entered:
			case <-time.After(5 * time.Second):
				t.Fatal("no operation resumed")
			}
			if tc.replace {
				change := soloapi.ContextChange{TurnID: "replacement", Pending: models.ContextCommandCompact, Text: "compact again"}
				if err := svc.WriteContextChange(t.Context(), row.ID, change, time.Now()); err != nil {
					t.Fatal(err)
				}
			}
			resume()
			waitFor(t, "reattach completion", func() bool { return svc.lookup(row.ID).sess.Ready() })
			after, err := svc.Load(row.ID)
			if err != nil {
				t.Fatal(err)
			}
			if after.ContextResetPending != tc.want || (tc.failure == nil && after.ContextResetTurnID != "") {
				t.Fatalf("reset = %q, owner = %q", after.ContextResetPending, after.ContextResetTurnID)
			}
		})
	}
}
