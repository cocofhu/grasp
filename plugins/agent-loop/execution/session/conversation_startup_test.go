package session

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	turnqueue "github.com/cocofhu/grasp/plugins/conversation/queue"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/sessionstate"
	conversationschema "github.com/cocofhu/grasp/plugins/conversation/records/schema"
	"github.com/cocofhu/grasp/plugins/sandbox/gateway"
	"github.com/cocofhu/grasp/plugins/sandbox/gateway/sandboxtest"
	sandboxschema "github.com/cocofhu/grasp/plugins/sandbox/records/schema"
)

func TestConversationRecoveryLeavesNewSandboxCreationAlone(t *testing.T) {
	for _, status := range []string{"creating", "pulling"} {
		t.Run(status, func(t *testing.T) {
			acp, port := fakeACPServer(t)
			defer acp.Close()
			creating, release := make(chan struct{}), make(chan struct{})
			var once sync.Once
			unblock := func() { once.Do(func() { close(release) }) }
			var proxy *httptest.Server
			conversation, sbx, _, db, _ := newConversationFixtureWithManager(t, port, 3, func(testGateway *sandboxtest.FakeGateway) *gateway.Manager {
				proxy = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					if r.Method == http.MethodPost && r.URL.Path == "/api/v1/sandboxes" {
						close(creating)
						select {
						case <-release:
						case <-r.Context().Done():
							return
						}
					}
					testGateway.Server.Config.Handler.ServeHTTP(w, r)
				}))
				return gateway.NewManager(sandboxtest.Client(proxy.URL, ""), gateway.ManagerOptions{InstallationID: sandboxtest.InstallationID, WorkspaceDir: "/root/workspace"})
			})
			defer proxy.Close()
			defer unblock()
			view, err := startWithMessage(t, conversation, "evaluate this plan")
			if err != nil {
				t.Fatal(err)
			}
			defer func() {
				unblock()
				settleStartup(t, conversation, view.ID)
			}()
			select {
			case <-creating:
			case <-time.After(5 * time.Second):
				t.Fatal("gateway create did not start")
			}
			if err := db.Model(&sandboxschema.Sandbox{}).Where("id = ?", view.SandboxID).Update("status", status).Error; err != nil {
				t.Fatal(err)
			}
			waitFor(t, "first message persisted while preparing", func() bool {
				messages, _ := conversation.Messages(view.ID, "alice")
				return len(messages) == 1 && messages[0].Role == "user"
			})

			// The gateway has not assigned an id yet. Recovery must not probe
			// the local correlation name and turn the expected 404 into failure.
			sbx.RecoverProjectSandboxes(context.Background())
			row, err := sbx.Get(view.SandboxID)
			if err != nil || string(row.Status) != status || row.Error != "" {
				t.Fatalf("recovery interrupted a new sandbox: %+v %v", row, err)
			}
			unblock()
			waitFor(t, "first message answered after creation", func() bool {
				messages, _ := conversation.Messages(view.ID, "alice")
				return len(messages) == 2 && messages[1].Role == "assistant" && messages[1].Status == "ok" && messages[1].Content == "hi"
			})
		})
	}
}

func settleStartup(t *testing.T, conversation *Service, id string) {
	t.Helper()
	waitFor(t, "new sandbox startup finished", func() bool {
		row, err := conversation.Require(id, "alice")
		return err == nil && row.Status == sessionstate.Running
	})
	if active, ok := conversation.findQueue(id).Active(); ok {
		_ = cancelFixtureTurn(t, conversation, id, "alice", active.ID)
	}
	waitFor(t, "startup turn settled", func() bool { return !conversation.lookup(id).sess.Snapshot().Busy })
	_, _ = conversation.Close(context.Background(), id, "alice")
}

func TestConversationPreparationFailurePersistsReply(t *testing.T) {
	for _, status := range []string{"failed", "stopped"} {
		t.Run(status, func(t *testing.T) {
			conversation, _, _, db := newConversationFixture(t, 0, 3)
			row := conversationschema.Conversation{ID: "preparing", UserID: "alice", AgentName: "agentA", Status: sessionstate.Error, Error: "sandbox startup failed"}
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			if status == "stopped" {
				row.Status, row.Error = sessionstate.Starting, ""
				cancel()
			}
			if err := db.Create(&row).Error; err != nil {
				t.Fatal(err)
			}
			chat := &conversationChat{svc: conversation, id: row.ID}
			turn := &conversationTurn{ID: "first-turn", Claim: "worker", Text: "evaluate this plan"}
			persist := turnqueue.Persister(conversation.runtime.PendingStore(), row.ID, func(q *conversationTurn) string { return q.ID })
			if err := persist(turn, true, nil); err != nil {
				t.Fatal(err)
			}
			_, err := chat.execute(ctx, turn)
			if err == nil {
				t.Fatal("expected preparation to fail")
			}
			messages, err := conversation.Messages(row.ID, "alice")
			if err != nil || len(messages) != 2 {
				t.Fatalf("preparation failure must survive reload as a visible reply: %+v %v", messages, err)
			}
			user, reply := messages[0], messages[1]
			if string(user.Status) != status || reply.Role != "assistant" || reply.ID != "reply:"+user.ID || reply.TurnID != user.ID || string(reply.Status) != status || reply.Error == "" || reply.Error != user.Error {
				t.Fatalf("failure lost its turn or status: user=%+v reply=%+v", user, reply)
			}
			if status == "failed" && !strings.Contains(reply.Error, "sandbox startup failed") {
				t.Fatalf("startup error was lost: %q", reply.Error)
			}
		})
	}
}
