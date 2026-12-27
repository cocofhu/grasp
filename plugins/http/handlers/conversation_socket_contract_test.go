package handlers_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/gorilla/websocket"
	"gorm.io/gorm"

	"github.com/cocofhu/grasp/plugins/conversation/records/api/message"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/sessionstate"
	conversationschema "github.com/cocofhu/grasp/plugins/conversation/records/schema"
	"github.com/cocofhu/grasp/plugins/sandbox/gateway/sandboxtest"
	"github.com/cocofhu/grasp/plugins/sandbox/records/api/sandboxstate"
	sandboxschema "github.com/cocofhu/grasp/plugins/sandbox/records/schema"
	"github.com/cocofhu/grasp/plugins/storage/blob"
	"github.com/cocofhu/grasp/plugins/usage/api/tokens"
)

func TestM4ConversationSocketContract(t *testing.T) {
	chatter := &m4ConversationSocketChatter{begin: make(chan m4ConversationSocketCall, 1)}
	hn := newHarness(t, chatter)
	rejectStop := installM4ConversationStopFailure(t, hn)

	hn.h.Preview = newPreviewFixture(hn.db, hn.mgr)
	session := seedSocketProject(t, hn)
	browserURI := "/api/conversations/" + session.ID
	drawerURI := "/embed-api/conversations/" + session.ID + "/chat"
	server := httptest.NewServer(hn.r)
	defer server.Close()
	withOrigin := http.Header{"Origin": {server.URL}}
	browserHeaders := withOrigin.Clone()
	browserHeaders.Set("Cookie", (&http.Cookie{Name: "cf_session", Value: hn.cookie}).String())
	wrongOrigin := browserHeaders.Clone()
	wrongOrigin.Set("Origin", "https://unrelated.example")
	plain := &websocket.Dialer{HandshakeTimeout: 3 * time.Second}
	assertM4InvalidSocketNegotiation(t, server, browserURI+"/chat", "", browserHeaders)
	for _, denied := range []m4ConversationSocketDenial{
		{"browser_anonymous", browserURI + "/chat", "authentication_required", "", plain, withOrigin, 401},
		{"browser_origin", browserURI + "/chat", "cross_origin_session_request", "", plain, wrongOrigin, 403},
		{"browser_owner", "/api/conversations/wrong-owner/chat", "session_not_found", "", plain, browserHeaders, 404},
	} {
		assertM4ConversationSocketDenial(t, server.URL, denied)
	}
	drawer := checkM4DrawerHandshake(t, hn, server, drawerURI, session.ID, session.UserID)
	connect := func(dialer *websocket.Dialer, path string, headers http.Header, protocol string) *websocket.Conn {
		t.Helper()
		conn, response, err := dialer.DialContext(t.Context(), wsURL(server.URL, path), headers)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = conn.Close() })
		if response.StatusCode != http.StatusSwitchingProtocols || conn.Subprotocol() != protocol || response.Header.Get("Cache-Control") != "" {
			t.Fatalf("%s upgrade status %d protocol %q cache %q", path, response.StatusCode, conn.Subprotocol(), response.Header.Get("Cache-Control"))
		}
		t.Logf("CONVERSATION_SOCKET upgrade %s status=%d protocol=%q cache=%q", path, response.StatusCode, protocol, response.Header.Get("Cache-Control"))
		_ = conn.SetReadDeadline(time.Now().Add(3 * time.Second))
		return conn
	}
	first := connect(plain, browserURI+"/chat", browserHeaders, "")
	initial := readM4ConversationSocketFrame(t, first)
	if initial.StreamID == "" {
		t.Fatal("missing stream ID on subscribe")
	}
	if initial.Event != "queue_state" || initial.Busy || initial.Status != "running" || initial.SandboxID != session.SandboxID {
		t.Fatalf("initial Conversation queue state: %+v", initial)
	}
	const clientMessageID = "10bfcf5e-5007-4b56-a63b-daf75771598f"
	userMsgID := startM4ConversationSocketTurn(t, hn, first, browserURI, clientMessageID)
	var active m4ConversationSocketCall
	select {
	case active = <-chatter.begin:
	case <-time.After(3 * time.Second):
		t.Fatal("original worker did not reach the Agent")
	}
	active.chunk("earlier ")
	seen := readM4ConversationSocketACP(t, first)
	if seen.Data.Data.Update.Content.Text != "earlier " {
		t.Fatalf("first chunk = %+v", seen)
	}
	_ = first.Close()
	active.chunk("later")
	assertStaleConversationCursor(t, connect(plain, fmt.Sprintf("%s/chat?after=%d&streamId=previous", browserURI, seen.Seq), browserHeaders, ""), initial.StreamID)
	assertStaleConversationCursor(t, connect(plain, fmt.Sprintf("%s/chat?after=%d", browserURI, seen.Seq), browserHeaders, ""), initial.StreamID)
	reconnected := connect(plain, fmt.Sprintf("%s/chat?after=%d&streamId=%s", browserURI, seen.Seq, initial.StreamID), browserHeaders, "")
	current := readM4ConversationSocketFrame(t, reconnected)
	if current.ActiveItem.ClientMessageID != clientMessageID || current.UserMsgID != userMsgID {
		t.Fatalf("wrong reconnect correlation: %+v", current)
	}
	later := readM4ConversationSocketFrame(t, reconnected)
	if current.Event != "queue_state" || !current.Busy || current.UserMsgID == "" || later.Seq != seen.Seq+1 || later.Type != "acp" || later.Data.Data.Update.Content.Text != "later" {
		t.Fatalf("wrong head and replay: %+v and %+v", current, later)
	}

	if drawer != nil {
		embedded := connect(drawer, drawerURI+"?after=invalid", withOrigin, "grasp-conversation-embed")
		embeddedHead := readM4ConversationSocketFrame(t, embedded)
		embeddedTurn := readM4ConversationSocketACP(t, embedded)
		if embeddedHead.Event != "queue_state" || embeddedHead.UserMsgID != current.UserMsgID || embeddedTurn.Seq != later.Seq || embeddedTurn.Data.Data.Update.Content.Text != "earlier later" {
			t.Fatalf("wrong original drawer replay: %+v and %+v", embeddedHead, embeddedTurn)
		}
		assertM4ConversationDrawerCannotCancel(t, embedded, active.ctx, userMsgID)
	}
	assertCorrelatedConversationQueue(t, hn, reconnected, session.ID)

	// Only the requester should reconnect. The original turn and both
	// waiters must survive a rejected stop until the owner tries again.
	rejectStop.Store(true)
	assertM4ConversationCancelRetry(t, reconnected, userMsgID, func() *websocket.Conn {
		return connect(plain, browserURI+"/chat", browserHeaders, "")
	})
}

func assertEmbedSocketAbsent(t *testing.T, server *httptest.Server, path string) {
	t.Helper()
	dialer := websocket.Dialer{HandshakeTimeout: 3 * time.Second}
	conn, response, err := dialer.DialContext(t.Context(), wsURL(server.URL, path), http.Header{"Origin": {server.URL}})
	if conn != nil {
		_ = conn.Close()
	}
	if !errors.Is(err, websocket.ErrBadHandshake) || response == nil || response.StatusCode != http.StatusNotFound {
		t.Fatalf("expected unmounted %s, response=%v err=%v", path, response, err)
	}
	body, err := io.ReadAll(response.Body)
	_ = response.Body.Close()
	if err != nil || string(body) != "not found: "+path {
		t.Fatalf("expected router 404 for %s, body=%q err=%v", path, body, err)
	}
}

func checkM4DrawerHandshake(t *testing.T, hn *harness, server *httptest.Server, drawerURI, id, user string) *websocket.Dialer {
	t.Helper()
	if !embedSelected() {
		assertEmbedSocketAbsent(t, server, drawerURI)
		return nil
	}
	newDrawerDialer := func(sessionID string) *websocket.Dialer {
		token := strings.TrimPrefix(m4ConversationQueueBearer(t, hn, sessionID, user)["Authorization"], "Bearer ")
		return &websocket.Dialer{HandshakeTimeout: 3 * time.Second, Subprotocols: []string{"grasp-conversation-embed", token}}
	}
	withOrigin := http.Header{"Origin": {server.URL}}
	plain := &websocket.Dialer{HandshakeTimeout: 3 * time.Second}
	drawer := newDrawerDialer(id)
	drawerHeaders := withOrigin.Clone()
	drawerHeaders.Set("Sec-WebSocket-Protocol", strings.Join(drawer.Subprotocols, ", "))
	assertM4InvalidSocketNegotiation(t, server, drawerURI, "no-store", drawerHeaders)
	for _, denied := range []m4ConversationSocketDenial{
		{"embed_missing_protocol", drawerURI, "embed_session_invalid", "", plain, withOrigin, 401},
		{"embed_invalid_scope", drawerURI, "embed_session_invalid", "no-store", newDrawerDialer("another-session"), withOrigin, 401},
	} {
		assertM4ConversationSocketDenial(t, server.URL, denied)
	}
	return drawer
}

func assertStaleConversationCursor(t *testing.T, stale *websocket.Conn, streamID string) {
	t.Helper()
	if head := readM4ConversationSocketFrame(t, stale); head.StreamID != streamID {
		t.Fatal("reconnect changed the active stream ID")
	}
	if replay := readM4ConversationSocketACP(t, stale); replay.Data.Data.Update.Content.Text != "earlier later" {
		t.Fatalf("old cursor truncated new stream: %+v", replay)
	}
	_ = stale.Close()
}

func installM4ConversationStopFailure(t *testing.T, hn *harness) *atomic.Bool {
	t.Helper()
	var rejectStop atomic.Bool
	if err := hn.db.Callback().Update().Before("gorm:update").Register("test:fail-cancel", func(tx *gorm.DB) {
		if tx.Statement.Schema != nil && tx.Statement.Schema.Name == "ChatPendingTurn" && rejectStop.Swap(false) {
			_ = tx.AddError(errors.New("temporary queue write failure"))
		}
	}); err != nil {
		t.Fatal(err)
	}
	return &rejectStop
}

func assertM4ConversationCancelRetry(t *testing.T, conn *websocket.Conn, userMsgID string, reconnect func() *websocket.Conn) {
	t.Helper()
	control := map[string]string{"type": "cancel", "turnId": userMsgID, "controlId": uuid.NewString()}
	retry := conn
	for attempt := range 2 {
		if err := retry.WriteJSON(control); err != nil {
			t.Fatal(err)
		}
		var closed *websocket.CloseError
		for {
			_, data, err := retry.ReadMessage()
			if err == nil && attempt != 0 {
				var replay struct{ Type string }
				if json.Unmarshal(data, &replay) != nil || replay.Type == "cancel_ack" {
					t.Fatalf("unexpected retry response: %s", data)
				}
				continue
			}
			if !errors.As(err, &closed) || closed.Code != websocket.CloseTryAgainLater || closed.Text != "cancel failed" {
				t.Fatalf("expected explicit cancel failure, got %v", err)
			}
			break
		}
		retry = reconnect()
		head := readM4ConversationSocketFrame(t, retry)
		if !head.Busy || head.UserMsgID != userMsgID || len(head.Items) != 2 {
			t.Fatalf("rejected cancellation changed queue: %+v", head)
		}
	}
	// The original rejection is final. A new click can issue a new control.
	assertM4ConversationBrowserCancel(t, retry, userMsgID)
}

func assertM4ConversationBrowserCancel(t *testing.T, conn *websocket.Conn, userMsgID string) {
	t.Helper()
	if err := conn.WriteJSON(map[string]string{"type": "cancel", "turnId": userMsgID, "controlId": uuid.NewString()}); err != nil {
		t.Fatal(err)
	}
	for {
		terminal := readM4ConversationSocketFrame(t, conn)
		if terminal.Event == "turn_done" {
			if !terminal.Interrupted || terminal.Waiting != 2 || terminal.UserMsgID != userMsgID {
				t.Fatalf("wrong browser terminal frame: %+v", terminal)
			}
			return
		}
	}
}

func assertCorrelatedConversationQueue(t *testing.T, hn *harness, conn *websocket.Conn, id string) {
	t.Helper()
	path := "/api/conversations/" + id + "/turns"
	for _, steer := range []bool{false, true} {
		w := hn.do(http.MethodPost, path, map[string]any{"text": "missing ID", "steer": steer})
		if w.Code != http.StatusBadRequest || !strings.Contains(w.Body.String(), "client_message_id_invalid") {
			t.Fatalf("missing client message ID (steer=%v): %d %s", steer, w.Code, w.Body)
		}
	}
	clientIDs := []string{uuid.NewString(), uuid.NewString()}
	var ids []string
	for _, key := range clientIDs {
		w := hn.do(http.MethodPost, path, map[string]any{"clientMessageId": key, "text": "hold this turn"})
		var accepted struct{ UserMsgID string }
		if w.Code != http.StatusAccepted || json.Unmarshal(w.Body.Bytes(), &accepted) != nil || accepted.UserMsgID == "" {
			t.Fatalf("submit: %d %s", w.Code, w.Body)
		}
		ids = append(ids, accepted.UserMsgID)
	}
	for {
		frame := readM4ConversationSocketFrame(t, conn)
		if frame.Event != "queue_state" || len(frame.Items) != 2 {
			continue
		}
		for i, item := range frame.Items {
			if ids[0] == ids[1] || item.ID != ids[i] || item.ClientMessageID != clientIDs[i] {
				t.Fatalf("distinct submissions must retain both IDs: %+v", frame)
			}
		}
		return
	}
}

func startM4ConversationSocketTurn(t *testing.T, hn *harness, first *websocket.Conn, browserURI, clientMessageID string) string {
	t.Helper()
	if w := hn.do(http.MethodPost, browserURI+"/turns", map[string]any{"text": "invalid", "clientMessageId": "invalid"}); w.Code != http.StatusBadRequest {
		t.Fatalf("invalid client message ID: %d %s", w.Code, w.Body)
	}
	w := hn.do(http.MethodPost, browserURI+"/turns", map[string]any{"text": "hold this turn", "clientMessageId": clientMessageID})
	if w.Code != http.StatusAccepted {
		t.Fatalf("start resident turn: %d %s", w.Code, w.Body)
	}
	var accepted struct{ UserMsgID string }
	if err := json.Unmarshal(w.Body.Bytes(), &accepted); err != nil || accepted.UserMsgID == "" || accepted.UserMsgID == clientMessageID {
		t.Fatalf("missing independent server message ID: %s", w.Body)
	}
	queued := readM4ConversationSocketFrame(t, first)
	if queued.Event != "queue_state" || len(queued.Items) != 1 || queued.Items[0].ClientMessageID != clientMessageID || queued.Items[0].ID != accepted.UserMsgID {
		t.Fatalf("wrong queue correlation: %+v", queued)
	}
	for {
		frame := readM4ConversationSocketFrame(t, first)
		if frame.Event == "turn_begin" {
			if frame.Item.ClientMessageID != clientMessageID || frame.Item.ID != accepted.UserMsgID {
				t.Fatalf("wrong turn correlation: %+v", frame)
			}
			return accepted.UserMsgID
		}
	}
}

func assertM4InvalidSocketNegotiation(t *testing.T, server *httptest.Server, path, cacheControl string, headers http.Header) {
	t.Helper()
	request, err := http.NewRequestWithContext(t.Context(), http.MethodGet, server.URL+path, nil)
	if err != nil {
		t.Fatal(err)
	}
	request.Header = headers.Clone()
	response, err := server.Client().Do(request)
	if err != nil {
		t.Fatal(err)
	}
	_ = response.Body.Close()
	if response.StatusCode != 400 || !strings.HasPrefix(response.Header.Get("Content-Type"), "text/plain") || response.Header.Get("Cache-Control") != cacheControl {
		t.Fatalf("invalid WebSocket negotiation: %d %v", response.StatusCode, response.Header)
	}
	t.Logf("CONVERSATION_SOCKET invalid %s status=%d cache=%q", path, response.StatusCode, cacheControl)
}

type m4ConversationSocketDenial struct {
	name, path, code, cacheControl string
	dialer                         *websocket.Dialer
	headers                        http.Header
	status                         int
}

func assertM4ConversationSocketDenial(t *testing.T, serverURL string, denied m4ConversationSocketDenial) {
	t.Helper()
	conn, response, err := denied.dialer.DialContext(t.Context(), wsURL(serverURL, denied.path), denied.headers)
	if conn != nil {
		_ = conn.Close()
	}
	if !errors.Is(err, websocket.ErrBadHandshake) || response == nil || response.StatusCode != denied.status {
		t.Fatalf("%s: response=%v err=%v", denied.name, response, err)
	}
	var value map[string]any
	decode := json.NewDecoder(response.Body).Decode(&value)
	_ = response.Body.Close()
	if decode != nil || value["code"] != denied.code || response.Header.Get("Cache-Control") != denied.cacheControl {
		t.Fatalf("%s: header=%v body=%v error=%v", denied.name, response.Header, value, decode)
	}
	if _, duplicate := value["error"]; duplicate || value["message"] == "" {
		t.Fatalf("%s: invalid error response in %v", denied.name, value)
	}
	t.Logf("CONVERSATION_SOCKET %s status=%d cache=%q body=%v", denied.name, denied.status, denied.cacheControl, value)
}

func assertM4ConversationDrawerCannotCancel(t *testing.T, embedded *websocket.Conn, active context.Context, userMsgID string) {
	t.Helper()
	if err := embedded.WriteJSON(map[string]string{"type": "cancel", "turnId": userMsgID, "controlId": uuid.NewString()}); err != nil {
		t.Fatal(err)
	}
	pongRead := errors.New("fixture received pong after reader processed cancel")
	embedded.SetPongHandler(func(appData string) error {
		if appData != "processed" {
			return fmt.Errorf("unexpected pong: %q", appData)
		}
		return pongRead
	})
	if err := embedded.WriteControl(websocket.PingMessage, []byte("processed"), time.Now().Add(3*time.Second)); err != nil {
		t.Fatal(err)
	}
	if _, _, err := embedded.ReadMessage(); !errors.Is(err, pongRead) {
		t.Fatalf("drawer cancel reader did not reach the following websocket control: %v", err)
	}
	select {
	case <-active.Done():
		t.Fatal("drawer canceled the resident turn through a WebSocket frame")
	default:
	}
}

type m4ConversationSocketItem struct{ ID, ClientMessageID string }

type m4ConversationSocketFrame struct {
	StreamID    string
	Items       []m4ConversationSocketItem
	Item        m4ConversationSocketItem
	ActiveItem  m4ConversationSocketItem
	Seq         int
	Type        string
	Event       string
	Status      string
	SandboxID   uint
	UserMsgID   string
	Busy        bool
	Interrupted bool
	Waiting     int
	Data        struct {
		Data struct {
			Update struct{ Content struct{ Text string } }
		}
	}
}

func readM4ConversationSocketFrame(t *testing.T, socket *websocket.Conn) m4ConversationSocketFrame {
	t.Helper()
	var frame m4ConversationSocketFrame
	if err := socket.ReadJSON(&frame); err != nil {
		t.Fatal(err)
	}
	return frame
}

func readM4ConversationSocketACP(t *testing.T, socket *websocket.Conn) m4ConversationSocketFrame {
	t.Helper()
	for {
		frame := readM4ConversationSocketFrame(t, socket)
		if frame.Type == "acp" {
			return frame
		}
	}
}

type m4ConversationSocketCall struct {
	ctx  context.Context
	send func(json.RawMessage)
}

func (c m4ConversationSocketCall) chunk(text string) {
	c.send(json.RawMessage(fmt.Sprintf(`{"op":"event","opId":"original-turn","data":{"sessionId":"original-agent","type":"session_update","update":{"sessionUpdate":"agent_message_chunk","content":{"type":"text","text":%q}}}}`, text)))
}

type m4ConversationSocketChatter struct{ begin chan m4ConversationSocketCall }

func (c *m4ConversationSocketChatter) ChatWithTimeout(ctx context.Context, _ uint, _ string, _ []blob.PromptImage, _ time.Duration, _ *message.ChatExecution, onEvent func(json.RawMessage)) (*tokens.TokenUsage, tokens.TokenUsageByModel, error) {
	c.begin <- m4ConversationSocketCall{ctx: ctx, send: onEvent}
	<-ctx.Done()
	return nil, nil, ctx.Err()
}

func (*m4ConversationSocketChatter) Cancel(uint) {}

func seedSocketProject(t *testing.T, hn *harness) conversationschema.Conversation {
	acp, port := sandboxtest.ACPServer(t)
	t.Cleanup(acp.Close)
	hn.fg.ACPPort = port
	project := "project-m4-conversation-socket-session"
	sandbox := sandboxschema.Sandbox{
		Name: sandboxtest.LocalID("m4-conversation-socket"), ProjectID: project, ProjectOwner: "admin", Token: "test-password", SupportsACP: true,
		Status: sandboxstate.SandboxStatusRunning,
	}
	seedM4HTTPRows(t, hn, &sandbox)
	hn.fg.Seed(sandbox.Name)
	session := conversationschema.Conversation{ID: "m4-conversation-socket-session", ProjectID: project, SpaceID: "root", ChatID: "fixture-chat", UserID: "admin", SandboxID: sandbox.ID, Status: sessionstate.Running}
	seedM4HTTPRows(t, hn, &session, &conversationschema.Conversation{ID: "wrong-owner", UserID: "different-user", Status: sessionstate.Running})
	t.Cleanup(func() { _, _ = hn.h.Conversation.Close(context.Background(), session.ID, session.UserID) })
	return session
}
