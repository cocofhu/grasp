package session

import (
	"context"
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/google/uuid"
	"github.com/gorilla/websocket"

	"github.com/cocofhu/grasp/link"
	conversationopsapi "github.com/cocofhu/grasp/plugins/agent-loop/execution/api"
	agentapi "github.com/cocofhu/grasp/plugins/agent/catalog/api"
	turnqueue "github.com/cocofhu/grasp/plugins/conversation/queue"
	conversationapi "github.com/cocofhu/grasp/plugins/conversation/records/api"
	messageapi "github.com/cocofhu/grasp/plugins/conversation/records/api/message"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/sessionstate"
	conversationrecords "github.com/cocofhu/grasp/plugins/conversation/records/api/storage"
	conversationschema "github.com/cocofhu/grasp/plugins/conversation/records/schema"
	"github.com/cocofhu/grasp/plugins/projects/repositories/api/reporef"
	changesapi "github.com/cocofhu/grasp/plugins/projects/workspaces/api/changes"
	captureapi "github.com/cocofhu/grasp/plugins/projects/workspaces/api/changes/capture"
	"github.com/cocofhu/grasp/plugins/sandbox/gateway"
	"github.com/cocofhu/grasp/plugins/sandbox/gateway/sandboxtest"
	sandboxops "github.com/cocofhu/grasp/plugins/sandbox/manager"
)

type blockingBaseline struct {
	changesapi.Capture
	entered *atomic.Bool
	release <-chan struct{}
}

func (b blockingBaseline) Initialize(ctx context.Context, _ changesapi.Scope) {
	b.entered.Store(true)
	select {
	case <-b.release:
	case <-ctx.Done():
	}
}
func (blockingBaseline) Finish(context.Context, changesapi.Scope) {}

func TestSteerDuringBindPreservesFirstPrompt(t *testing.T) {
	verifySteerBeforeDispatch(t, false, nil)
}
func TestSteerDuringBaselinePreservesFirstPrompt(t *testing.T) {
	t.Run("text", func(t *testing.T) { verifySteerBeforeDispatch(t, true, nil) })
	t.Run("annotated", func(t *testing.T) {
		verifySteerBeforeDispatch(t, true, []messageapi.ReactAnnotation{{Selector: "#heading", Label: "heading", URL: "http://localhost/"}})
	})
}
func verifySteerBeforeDispatch(t *testing.T, baseline bool, annotations []messageapi.ReactAnnotation) {
	t.Helper()
	var mu sync.Mutex
	var ops []string
	original, _ := sandboxtest.ACPServerFramesOnChat(t, func(raw []byte) {
		var msg struct{ OpID string }
		if err := json.Unmarshal(raw, &msg); err != nil {
			t.Error(err)
		}
		mu.Lock()
		ops = append(ops, msg.OpID)
		mu.Unlock()
	}, map[string]any{"type": "prompt_done", "stopReason": "end_turn"})
	defer original.Close()
	var entered atomic.Bool
	proceed := make(chan struct{})
	unblock := sync.OnceFunc(func() { close(proceed) })
	bridge := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !baseline && r.Method == http.MethodPut && strings.HasPrefix(r.URL.Path, "/api/chat-bindings/") {
			entered.Store(true)
			<-proceed
		}
		original.Config.Handler.ServeHTTP(w, r)
	}))
	defer bridge.Close()
	defer unblock()
	s, row := readySourceAt(t, bridge.Listener.Addr().(*net.TCPAddr).Port)
	if baseline {
		row.Repos = []reporef.SessionRepo{{Name: "repo", RepoDirName: "repo"}}
		if err := s.db.Model(&conversationschema.Conversation{}).Where("id = ?", row.ID).Select("Repos").Updates((*conversationschema.Conversation)(row)).Error; err != nil {
			t.Fatal(err)
		}
		s.sbx.(interface{ SetWorkspaceChanges(captureapi.Resident) }).SetWorkspaceChanges(captureapi.Resident{
			Bind: func(captureapi.Guest) changesapi.Capture {
				return blockingBaseline{entered: &entered, release: proceed}
			},
		})
	}
	send := func(text string, picks []messageapi.ReactAnnotation) string {
		t.Helper()
		ack, err := s.QueueTurn(row.ID, row.UserID, conversationopsapi.TurnInput{ClientMessageID: uuid.NewString(), Text: text, Annotations: picks})
		if err != nil {
			t.Fatal(err)
		}
		return ack.UserMsgID
	}
	first := send("first", nil)
	waitFor(t, "preparation barrier", entered.Load)
	second := send("second", annotations)
	if out, err := s.SteerQueued(t.Context(), row.ID, row.UserID, second); err != nil || out != turnqueue.SteerOutcomeNext {
		t.Fatalf("steer %q: %v", out, err)
	}
	unblock()
	waitFor(t, "queue drained", s.findQueue(row.ID).Idle)
	messages, err := s.Messages(row.ID, row.UserID)
	mu.Lock()
	defer mu.Unlock()
	if err != nil || len(messages) != 4 || messages[1].Status != messageapi.ConversationMessageStatusOK ||
		messages[3].Status != messageapi.ConversationMessageStatusOK || !slices.Equal(ops, []string{gateway.TurnOperation(first), gateway.TurnOperation(second)}) {
		t.Fatalf("delivered %v, want [%s %s], history length=%d err=%v", ops, first, second, len(messages), err)
	}
}

func TestFirstDispatchReattachesAfterUnconfirmedCancellation(t *testing.T) {
	original, _ := sandboxtest.ACPServer(t)
	defer original.Close()
	var running, cancels, observers, prompts atomic.Int32
	var op atomic.Value
	bridge := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/ws" && r.URL.Path != link.TurnStartPath && r.URL.Path != link.TurnObservePath {
			original.Config.Handler.ServeHTTP(w, r)
			return
		}
		up := websocket.Upgrader{}
		c, e := up.Upgrade(w, r, nil)
		if e != nil {
			t.Error(e)
			return
		}
		defer func() { _ = c.Close() }()
		if id := r.URL.Query().Get("operation"); r.URL.Path == link.TurnObservePath {
			if id != op.Load() {
				t.Errorf("observing %q instead of %v", id, op.Load())
			}
			observers.Add(1)
			_ = c.WriteJSON(sandboxtest.TurnSnapshot(r, nil))
		}
		for {
			var msg map[string]any
			if c.ReadJSON(&msg) != nil {
				return
			}
			switch msg["op"] {
			case link.TurnAck:
				msg["op"] = link.TurnReleased
				_ = c.WriteJSON(msg)
			case "connect", "restart_agent":
				_ = c.WriteJSON(map[string]any{"op": "connected", "connectId": msg["connectId"], "sessionId": "native", "resumed": false})
			case link.TurnStart:
				_ = c.WriteJSON(sandboxtest.TurnSnapshot(r, nil))
				prompts.Add(1)
				op.Store(msg["opId"])
				_ = c.WriteJSON(map[string]any{"op": "event", "turnSeq": 1, "opId": msg["opId"], "data": map[string]any{"type": "prompt_begin"}})
				running.Add(1)
			case "cancel":
				cancels.Add(1)
				// Lose the first cancellation before the operation stops or acknowledges it.
				if r.URL.Path != link.TurnObservePath {
					return
				}
				running.Store(0)
				_ = c.WriteJSON(map[string]any{"op": "event", "turnSeq": 2, "opId": op.Load(), "data": map[string]any{"type": "prompt_done", "stopReason": "cancelled"}})
			}
		}
	}))
	defer bridge.Close()
	s, source := readySourceAt(t, bridge.Listener.Addr().(*net.TCPAddr).Port)
	setGrants(t, s, "send_message")
	id := runWorkspaceTool(t, s.firstTurnFixture, source, map[string]any{"agentName": source.AgentName, "prompt": "review"}).TargetSessionID
	waitFor(t, "agent running", func() bool { return running.Load() == 1 })
	if err := cancelFixtureTurn(t, s, id, source.UserID, fixtureTurnID(t, s, id)); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "queue ended", s.findQueue(id).Idle)
	n, active := pendingTurnCount(t, s, id)
	msgs, err := s.Messages(id, source.UserID)
	if err != nil || len(msgs) != 2 {
		t.Fatalf("messages %v %v", msgs, err)
	}
	t.Logf("cancel returns success, cancels=%d, observers=%d, running=%d, pending=%d/%d, message=%v", cancels.Load(), observers.Load(), running.Load(), n, active, msgs[1].Status)
	if prompts.Load() != 1 || observers.Load() != 1 || running.Load() != 0 || n != 0 || msgs[1].Status != messageapi.ConversationMessageStatusStopped {
		t.Fatal("did not confirm cancellation of the original operation")
	}
}

func TestNextModelChangeDuringBindKeepsCurrentPrompt(t *testing.T) {
	var sends, releases atomic.Int32
	original, _ := sandboxtest.ACPServerFramesOnChat(t, func([]byte) { sends.Add(1) }, map[string]any{"type": "prompt_done", "stopReason": "end_turn"})
	defer original.Close()
	entered, proceed := make(chan struct{}), make(chan struct{})
	unblock := sync.OnceFunc(func() { close(proceed) })
	signalBind := sync.OnceFunc(func() { close(entered) })
	bridge := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == "PUT" && strings.HasPrefix(r.URL.Path, "/api/chat-bindings/") {
			signalBind()
			<-proceed
		}
		if r.Method == "DELETE" {
			releases.Add(1)
		}
		original.Config.Handler.ServeHTTP(w, r)
	}))
	defer bridge.Close()
	defer unblock()
	s, src := readySourceAt(t, bridge.Listener.Addr().(*net.TCPAddr).Port)
	insertConversationModelConfig(t, s.db)
	_, err := s.QueueTurn(src.ID, src.UserID, conversationopsapi.TurnInput{ClientMessageID: "job", Text: "do my job"})
	if err != nil {
		t.Fatal(err)
	}
	waitFor(t, "bind", func() bool {
		select {
		case <-entered:
			return true
		default:
			return false
		}
	})
	changed, err := s.SetCurrentModelRouteSettings(t.Context(), src.ID, src.UserID, nil, new("aux2"), nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	unblock()
	waitFor(t, "settled", s.findQueue(src.ID).Idle)
	rows, e := s.Messages(src.ID, src.UserID)
	if e != nil || len(rows) == 0 {
		t.Fatalf("messages: %v, error: %v", rows, e)
	}
	t.Logf("next model=%s sends=%d releases=%d messages=%d, last status=%s", changed.CurrentModelID, sends.Load(), releases.Load(), len(rows), rows[len(rows)-1].Status)
	if sends.Load() != 1 || releases.Load() != 0 || rows[len(rows)-1].Status != messageapi.ConversationMessageStatusOK {
		t.Fatal("changing next model aborted active turn")
	}
	current, err := s.Load(src.ID)
	if err != nil || current.AppliedModelID == "aux2" || current.CurrentModelID != "aux2" {
		t.Fatalf("next choice was not kept separate from applied model: %v", err)
	}
	if _, err := s.QueueTurn(src.ID, src.UserID, conversationopsapi.TurnInput{ClientMessageID: uuid.NewString(), Text: "next task"}); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "next turn", s.findQueue(src.ID).Idle)
	current, err = s.Load(src.ID)
	if err != nil || current.AppliedModelID != "aux2" || sends.Load() != 2 {
		t.Fatalf("next turn did not use the pending route: %v, sends=%d", err, sends.Load())
	}
}

type changeRouteBeforeBind struct {
	sandboxops.ProjectRuntime
	service *Service
	calls   atomic.Int32
}

func (g *changeRouteBeforeBind) BindChat(ctx context.Context, row conversationapi.ChatBinding, agent agentapi.Agent, effort string) (map[string]string, error) {
	if g.calls.Add(1) == 1 {
		if _, err := g.service.SetCurrentModelRouteSettings(ctx, row.ID, row.UserID, nil, new("aux2"), nil, nil); err != nil {
			return nil, err
		}
	}
	return g.ProjectRuntime.BindChat(ctx, row, agent, effort)
}

func TestRouteChangedBeforeAdmissionIsResolvedAgain(t *testing.T) {
	var sends atomic.Int32
	bridge, port := sandboxtest.ACPServerFramesOnChat(t, func([]byte) { sends.Add(1) }, map[string]any{"type": "prompt_done", "stopReason": "end_turn"})
	defer bridge.Close()
	s, src := readySourceAt(t, port)
	insertConversationModelConfig(t, s.db)
	guest := &changeRouteBeforeBind{ProjectRuntime: s.env, service: s}
	s.env = guest
	if _, err := s.QueueTurn(src.ID, src.UserID, conversationopsapi.TurnInput{ClientMessageID: uuid.NewString(), Text: "only once"}); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "settled", s.findQueue(src.ID).Idle)
	current, err := s.Load(src.ID)
	if err != nil || current.AppliedModelID != "aux2" || guest.calls.Load() != 2 || sends.Load() != 1 {
		t.Fatalf("stale route persisted, err=%v binds=%d sends=%d", err, guest.calls.Load(), sends.Load())
	}
}

func TestReattachRetainsQuestionsAndForms(t *testing.T) {
	seeded := make(chan struct{})
	var peer *Service
	var srcID string
	var opID atomic.Value
	var observers atomic.Int32
	original, _ := sandboxtest.ACPServerStream(t, func(msg []byte) {
		<-seeded
		var turn struct{ OpID string }
		if err := json.Unmarshal(msg, &turn); err != nil {
			t.Error(err)
			return
		}
		if err := peer.StoreInteraction(t.Context(), srcID, []messageapi.ReactQuestion{{ID: "q1", Prompt: "Which one?"}}, []messageapi.ReactForm{{Fields: []messageapi.ReactFormField{{Name: "url", Label: "URL"}}}}); err != nil {
			t.Error(err)
		}
		opID.Store(turn.OpID)
	}, true, map[string]any{"type": "prompt_begin"})
	defer original.Close()
	bridge := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != link.TurnObservePath || opID.Load() == nil {
			original.Config.Handler.ServeHTTP(w, r)
			return
		}
		up := websocket.Upgrader{}
		conn, e := up.Upgrade(w, r, nil)
		if e != nil {
			t.Error(e)
			return
		}
		defer func() { _ = conn.Close() }()
		id := opID.Load().(string)
		observers.Add(1)
		events := []any{
			map[string]any{"op": "event", "opId": id, "data": map[string]any{"type": "prompt_begin"}},
			conversationChunk(id, "agent_message_chunk", "choose"),
			map[string]any{"op": "event", "opId": id, "data": map[string]any{"type": "prompt_done", "stopReason": "end_turn"}},
		}
		_ = conn.WriteJSON(sandboxtest.TurnSnapshot(r, sandboxtest.TurnEvents(events...)))
		sandboxtest.ReleaseTurn(t, conn, r)
	}))
	defer bridge.Close()
	s, _, _, _, _ := newConversationFixtureWithHost(t, bridge.Listener.Addr().(*net.TCPAddr).Port, 3)
	peer, _ = newSiblingController(t, s, WithFileDeliveryReplies(conversationrecords.NewFileDeliveryReplies(s.db)))
	view, err := s.Create(t.Context(), "alice", conversationopsapi.CreateInput{ProjectID: testProject(t, s, nil), AgentName: "agentA"})
	if err != nil {
		t.Fatal(err)
	}
	srcID = view.ID
	close(seeded)
	setGrants(t, s, "ask_question", "ask_form")
	waitFor(t, "running", func() bool {
		v, err := s.Load(srcID)
		return err == nil && v.Status == sessionstate.Running
	})
	_, err = s.QueueTurn(srcID, "alice", conversationopsapi.TurnInput{ClientMessageID: uuid.NewString(), Text: "ask"})
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if c := s.env.SessionClient(srcID); c != nil {
			c.Close()
		}
	}()
	waitFor(t, "idle", s.findQueue(srcID).Idle)
	rows, err := s.Messages(srcID, "alice")
	if err != nil || len(rows) != 2 {
		t.Fatalf("err=%v rows=%v", err, rows)
	}
	reply := rows[1]
	t.Logf("status=%v text=%q questions=%v forms=%v observers=%d", reply.Status, reply.Content, reply.Questions, reply.Forms, observers.Load())
	if observers.Load() != 1 || reply.Content != "choose" || reply.Status != messageapi.ConversationMessageStatusOK {
		t.Fatal("reply did not recover")
	}
	if len(reply.Questions) != 1 || reply.Questions[0].ID != "q1" || len(reply.Forms) != 1 || len(reply.Forms[0].Fields) != 1 || reply.Forms[0].Fields[0].Name != "url" {
		t.Fatal("lost questions and forms")
	}
}
