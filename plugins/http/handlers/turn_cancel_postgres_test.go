package handlers_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/gorilla/websocket"
	"gorm.io/gorm"

	"github.com/cocofhu/grasp/internal/databasetest"
	"github.com/cocofhu/grasp/internal/plugintest"
	conversationopsapi "github.com/cocofhu/grasp/plugins/agent-loop/execution/api"
	sessionapp "github.com/cocofhu/grasp/plugins/agent-loop/execution/session"
	turnqueue "github.com/cocofhu/grasp/plugins/conversation/queue"
	turnqueueschema "github.com/cocofhu/grasp/plugins/conversation/queue/schema"
	conversationapi "github.com/cocofhu/grasp/plugins/conversation/records/api"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/message"
	"github.com/cocofhu/grasp/plugins/http/handlers"
	"github.com/cocofhu/grasp/plugins/sandbox/gateway/sandboxtest"
	"github.com/cocofhu/grasp/plugins/storage/blob"
	"github.com/cocofhu/grasp/plugins/storage/database"
	"github.com/cocofhu/grasp/plugins/usage/api/tokens"
)

type countedChat struct {
	*sandboxtest.RestoreChat
	cancels atomic.Int32
}

func (c *countedChat) ChatWithTimeout(ctx context.Context, id uint, text string, images []blob.PromptImage, timeout time.Duration, execution *message.ChatExecution, onEvent func(json.RawMessage)) (*tokens.TokenUsage, tokens.TokenUsageByModel, error) {
	usage, byModel, err := c.RestoreChat.ChatWithTimeout(ctx, id, text, images, timeout, execution, onEvent)
	if errors.Is(err, context.Canceled) {
		c.cancels.Add(1)
	}
	return usage, byModel, err
}

type stopFixture struct {
	t           *testing.T
	db          *gorm.DB
	chat        *countedChat
	owner, peer *sessionapp.Service
	servers     [2]*httptest.Server
	drain       func()
}

func newStopFixture(t *testing.T) *stopFixture {
	t.Helper()
	t.Setenv("GRASP_TEST_S3", databasetest.S3Server(t).Endpoint)
	dsn, root := databasetest.PostgresDSN(t), t.TempDir()
	db := openChatDB(t, dsn, root)
	seedChat(t, db)
	f := &stopFixture{t: t, db: db, chat: &countedChat{RestoreChat: sandboxtest.NewRestoreChat(true)}}
	replica := func(pool *gorm.DB) *sessionapp.Service {
		cache := plugintest.OpenQueueRedis(t, databasetest.RedisURL(), database.TenantID(pool))
		return chatReplica(t, pool, f.chat, cache)
	}
	f.owner = replica(db)
	f.peer = replica(openChatDB(t, dsn, root))
	for i, svc := range []*sessionapp.Service{f.owner, f.peer} {
		h := handlers.Handlers{Conversation: svc}
		router := gin.New()
		router.POST("/:id/stop", h.CancelConversationTurn)
		router.GET("/:id/chat", h.ConversationChat)
		f.servers[i] = httptest.NewServer(router)
		t.Cleanup(f.servers[i].Close)
	}
	f.drain = sync.OnceFunc(func() { close(f.chat.Release); waitChatDone(t, f.owner, db, chatID) })
	t.Cleanup(f.drain)
	return f
}

func (f *stopFixture) enqueue(text string) string {
	f.t.Helper()
	ack, err := f.owner.QueueTurn(chatID, chatUser, conversationopsapi.TurnInput{ClientMessageID: uuid.NewString(), Text: text})
	if err != nil {
		f.t.Fatal(err)
	}
	return ack.UserMsgID
}

func (f *stopFixture) running(n int) {
	f.t.Helper()
	sandboxtest.WaitFor(f.t, "prompt reached worker", func() bool { return len(f.chat.Seen()) == n })
}

func (f *stopFixture) check(order []string, calls []string, cancels int32) {
	f.t.Helper()
	rows, err := turnqueue.NewPendingStore(f.db).ReadQueue(f.t.Context(), chatID, false)
	if err != nil || len(rows) != len(order) {
		f.t.Fatalf("pending=%v want=%v err=%v", rows, order, err)
	}
	for i, id := range order {
		if rows[i].ID != id || rows[i].Started != (i == 0) {
			f.t.Fatalf("FIFO[%d]=%+v want=%s", i, rows[i], id)
		}
	}
	if got := f.chat.Seen(); !slices.Equal(got, calls) || f.chat.cancels.Load() != cancels {
		f.t.Fatalf("calls=%v cancels=%d want=%v/%d", got, f.chat.cancels.Load(), calls, cancels)
	}
	f.t.Logf("pending=%d prompts=%v cancelled prompts=%d", len(rows), calls, cancels)
}

func (f *stopFixture) post(node int, input conversationopsapi.CancelInput) (*http.Response, error) {
	body, _ := json.Marshal(input)
	srv := f.servers[node]
	return srv.Client().Post(srv.URL+"/"+chatID+"/stop", "application/json", bytes.NewReader(body))
}

func (f *stopFixture) http(node int, input conversationopsapi.CancelInput, status int) (conversationopsapi.CancelResult, error) {
	var result conversationopsapi.CancelResult
	resp, err := f.post(node, input)
	if err != nil {
		return result, err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != status {
		return result, fmt.Errorf("HTTP %d want %d", resp.StatusCode, status)
	}
	if status == http.StatusOK {
		err = json.NewDecoder(resp.Body).Decode(&result)
	}
	return result, err
}

func (f *stopFixture) writeStop(node int, input conversationopsapi.CancelInput) (*websocket.Conn, error) {
	url := "ws" + strings.TrimPrefix(f.servers[node].URL, "http") + "/" + chatID + "/chat"
	conn, _, err := websocket.DefaultDialer.DialContext(f.t.Context(), url, nil)
	if err != nil {
		return nil, err
	}
	if err := conn.WriteJSON(map[string]string{"type": "cancel", "turnId": input.TurnID, "controlId": input.ControlID}); err != nil {
		_ = conn.Close()
		return nil, err
	}
	return conn, nil
}

// Disconnect without reading the first control reply. Only a retry on
// the opposite transport will obtain the decision.
func (f *stopFixture) loseReply(node int, ws bool, input conversationopsapi.CancelInput) {
	f.t.Helper()
	if ws {
		conn, err := f.writeStop(node, input)
		if err != nil {
			f.t.Fatal(err)
		}
		defer func() { _ = conn.Close() }()
		// Wait outside the socket for actual delivery. Closing immediately
		// can drop the request along with the unread initial snapshot.
		sandboxtest.WaitFor(f.t, "A interrupted before losing its reply", func() bool {
			return f.chat.cancels.Load() == 1
		})
		return
	}
	response, err := f.post(node, input)
	if err != nil {
		f.t.Fatal(err)
	}
	_ = response.Body.Close()
}

func (f *stopFixture) ws(node int, input conversationopsapi.CancelInput) (conversationopsapi.CancelResult, error) {
	var result conversationopsapi.CancelResult
	conn, err := f.writeStop(node, input)
	if err != nil {
		return result, err
	}
	defer func() { _ = conn.Close() }()
	_ = conn.SetReadDeadline(time.Now().Add(8 * time.Second))
	for {
		var frame struct {
			Type string
			Seq  *int
			conversationopsapi.CancelResult
		}
		if err := conn.ReadJSON(&frame); err != nil {
			return result, err
		}
		if frame.Type == "cancel_ack" {
			if frame.Seq != nil {
				return result, fmt.Errorf("control advanced replay sequence %d", *frame.Seq)
			}
			return frame.CancelResult, nil
		}
	}
}

func (f *stopFixture) send(node int, ws bool, input conversationopsapi.CancelInput, state conversationapi.TurnState) {
	f.t.Helper()
	var result conversationopsapi.CancelResult
	var err error
	if ws {
		result, err = f.ws(node, input)
	} else {
		result, err = f.http(node, input, http.StatusOK)
	}
	want := conversationopsapi.CancelResult{CancelInput: input, OK: true, State: state}
	if err != nil || result != want {
		f.t.Errorf("node=%d ws=%v got=%+v want=%+v err=%v", node, ws, result, want, err)
	}
}

func (f *stopFixture) states(ids []string, want ...conversationapi.TurnState) {
	f.t.Helper()
	got, err := f.peer.TurnStates(f.t.Context(), chatID, chatUser, ids)
	if err != nil {
		f.t.Fatal(err)
	}
	for i, id := range ids {
		if got[id] != want[i] {
			f.t.Fatalf("turn[%d]=%v want=%v", i, got[id], want[i])
		}
	}
}

func TestPostgresCancelReplay(t *testing.T) {
	for _, ws := range []bool{false, true} {
		for _, normal := range []bool{false, true} {
			t.Run(fmt.Sprintf("ws-first=%t/normal=%t", ws, normal), func(t *testing.T) {
				f := newStopFixture(t)
				a := f.enqueue("A")
				f.running(1)
				input := conversationopsapi.CancelInput{TurnID: a, ControlID: uuid.NewString()}
				result, final, cancels := conversationapi.TurnActive, conversationapi.TurnStopped, int32(1)
				if normal {
					f.chat.Release <- struct{}{}
					result, final, cancels = conversationapi.TurnSucceeded, conversationapi.TurnSucceeded, 0
				} else {
					f.loseReply(1, ws, input)
				}
				waitChatDone(t, f.owner, f.db, chatID)
				b := f.enqueue("B")
				f.running(2)
				c := f.enqueue("C")
				if normal {
					f.send(1, ws, input, result)
				}
				for _, node := range []int{0, 1} {
					f.send(node, !ws, input, result)
					f.send(node, ws, input, result)
				}
				f.check([]string{b, c}, []string{"A", "B"}, cancels)
				ids := []string{a, b, c}
				f.states(ids, final, conversationapi.TurnActive, conversationapi.TurnQueued)
				f.drain()
				f.check(nil, []string{"A", "B", "C"}, cancels)
				f.states(ids, final, conversationapi.TurnSucceeded, conversationapi.TurnSucceeded)
			})
		}
	}
}

func (f *stopFixture) assertSingleReceipt(input conversationopsapi.CancelInput) {
	t := f.t
	t.Helper()
	var receipts []turnqueueschema.ChatQueueEdit
	if err := f.db.Where("session_id = ?", chatID).Find(&receipts).Error; err != nil {
		t.Fatal(err)
	}
	accepted := 0
	for _, receipt := range receipts {
		if slices.Equal(receipt.ItemIDs, []string{input.TurnID, input.ControlID}) && receipt.Taken && receipt.Done && receipt.ErrorCode == "" && receipt.Claim != "" {
			accepted++
		}
	}
	if accepted != 1 {
		t.Fatalf("got %d committed stops for one control", accepted)
	}
}

func TestPostgresCancelConcurrent(t *testing.T) {
	f := newStopFixture(t)
	a := f.enqueue("A")
	f.running(1)
	b, c, d := f.enqueue("B"), f.enqueue("C"), f.enqueue("D")
	input := conversationopsapi.CancelInput{TurnID: a, ControlID: uuid.NewString()}
	denied := conversationopsapi.CancelInput{TurnID: b, ControlID: uuid.NewString()}
	if _, err := f.peer.Cancel(t.Context(), chatID, "mallory", input); err == nil {
		t.Fatal("foreign user stopped A")
	}
	for _, bad := range []conversationopsapi.CancelInput{{}, {TurnID: a}, {ControlID: input.ControlID}, {TurnID: a, ControlID: " "}} {
		if _, err := f.http(1, bad, 400); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := f.ws(1, conversationopsapi.CancelInput{}); !websocket.IsCloseError(err, 1013) {
		t.Fatalf("untargeted WS control: %v", err)
	}
	if _, err := f.http(1, denied, 409); err != nil {
		t.Fatal(err)
	}
	if _, err := f.http(0, conversationopsapi.CancelInput{TurnID: uuid.NewString(), ControlID: uuid.NewString()}, 404); err != nil {
		t.Fatal(err)
	}
	f.check([]string{a, b, c, d}, []string{"A"}, 0)
	var wg sync.WaitGroup
	start := make(chan struct{})
	for i := range 12 {
		wg.Go(func() { <-start; f.send(i%2, i%4 < 2, input, conversationapi.TurnActive) })
	}
	close(start)
	wg.Wait()
	f.assertSingleReceipt(input)
	f.running(2)
	if _, err := f.peer.Cancel(t.Context(), chatID, "mallory", input); err == nil {
		t.Fatal("foreign user read receipt")
	}
	if _, err := f.http(1, conversationopsapi.CancelInput{TurnID: b, ControlID: input.ControlID}, 409); err != nil {
		t.Fatal(err)
	}
	if _, err := f.http(0, denied, 409); err != nil {
		t.Fatal("queued control activated on retry", err)
	}
	f.check([]string{b, c, d}, []string{"A", "B"}, 1)
	f.send(1, true, conversationopsapi.CancelInput{TurnID: b, ControlID: uuid.NewString()}, conversationapi.TurnActive)
	f.running(3)
	f.check([]string{c, d}, []string{"A", "B", "C"}, 2)
	if err := f.peer.RemoveQueued(chatID, chatUser, d); err != nil {
		t.Fatal(err)
	}
	f.drain()
	f.check(nil, []string{"A", "B", "C"}, 2)
	f.states([]string{a, b, c, d}, conversationapi.TurnStopped, conversationapi.TurnStopped, conversationapi.TurnSucceeded, conversationapi.TurnAbsent)
}

func TestPostgresCancelExpired(t *testing.T) {
	f := newStopFixture(t)
	if err := f.db.Callback().Create().Before("gorm:create").Register("test:expire", func(tx *gorm.DB) {
		if edit, ok := tx.Statement.Dest.(*turnqueueschema.ChatQueueEdit); ok {
			edit.ExpiresAt = 1
		}
	}); err != nil {
		t.Fatal(err)
	}
	a := f.enqueue("A")
	f.running(1)
	b := f.enqueue("B")
	input := conversationopsapi.CancelInput{TurnID: a, ControlID: uuid.NewString()}
	if _, err := f.http(0, input, 503); err != nil {
		t.Fatal(err)
	}
	if _, err := f.ws(1, input); !websocket.IsCloseError(err, 1013) {
		t.Fatalf("expired retry: %v", err)
	}
	f.check([]string{a, b}, []string{"A"}, 0)
	f.drain()
	f.check(nil, []string{"A", "B"}, 0)
}
