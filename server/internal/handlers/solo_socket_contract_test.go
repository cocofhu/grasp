package handlers_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/cocofhu/grasp/internal/sandboxgw/sandboxtest"

	"github.com/cocofhu/grasp/internal/models"
	"github.com/gorilla/websocket"
	"gorm.io/gorm"
)

func TestM4SoloSocketContract(t *testing.T) {
	hn := newHarness(t)
	rejectStop := installM4SoloStopFailure(t, hn)

	hn.h.Preview = newPreviewFixture(hn.db, hn.mgr)
	chatter := &m4SoloSocketChatter{begin: make(chan m4SoloSocketCall, 1)}
	hn.soloService().SetChatterForTest(chatter)
	session := seedSocketProject(t, hn)
	browserURI := "/api/solo/sessions/" + session.ID
	drawerURI := "/embed-api/solo/" + session.ID + "/chat"
	server := httptest.NewServer(hn.r)
	defer server.Close()
	withOrigin := http.Header{"Origin": {server.URL}}
	browserHeaders := withOrigin.Clone()
	browserHeaders.Set("Cookie", (&http.Cookie{Name: "cf_session", Value: hn.cookie}).String())
	wrongOrigin := browserHeaders.Clone()
	wrongOrigin.Set("Origin", "https://unrelated.example")
	newDrawerDialer := func(run string) *websocket.Dialer {
		token := strings.TrimPrefix(m4SoloQueueBearer(t, hn, run, session.UserID)["Authorization"], "Bearer ")
		return &websocket.Dialer{HandshakeTimeout: 3 * time.Second, Subprotocols: []string{"grasp-solo-embed", token}}
	}
	plain := &websocket.Dialer{HandshakeTimeout: 3 * time.Second}
	drawer := newDrawerDialer(session.ID)
	drawerHeaders := withOrigin.Clone()
	drawerHeaders.Set("Sec-WebSocket-Protocol", strings.Join(drawer.Subprotocols, ", "))
	for _, invalid := range []struct {
		path, cacheControl string
		headers            http.Header
	}{
		{browserURI + "/chat", "", browserHeaders},
		{drawerURI, "no-store", drawerHeaders},
	} {
		assertM4InvalidSocketNegotiation(t, server, invalid.path, invalid.cacheControl, invalid.headers)
	}
	for _, denied := range []m4SoloSocketDenial{
		{"browser_anonymous", browserURI + "/chat", "authentication_required", "", plain, withOrigin, 401},
		{"browser_origin", browserURI + "/chat", "cross_origin_session_request", "", plain, wrongOrigin, 403},
		{"browser_owner", "/api/solo/sessions/wrong-owner/chat", "session_not_found", "", plain, browserHeaders, 404},
		{"embed_missing_protocol", drawerURI, "embed_session_invalid", "", plain, withOrigin, 401},
		{"embed_invalid_scope", drawerURI, "embed_session_invalid", "no-store", newDrawerDialer("another-run"), withOrigin, 401},
	} {
		assertM4SoloSocketDenial(t, server.URL, denied)
	}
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
		t.Logf("SOLO_SOCKET upgrade %s status=%d protocol=%q cache=%q", path, response.StatusCode, protocol, response.Header.Get("Cache-Control"))
		_ = conn.SetReadDeadline(time.Now().Add(3 * time.Second))
		return conn
	}
	first := connect(plain, browserURI+"/chat", browserHeaders, "")
	initial := readM4SoloSocketFrame(t, first)
	if initial.StreamID == "" || !initial.EchoesClientMessageID {
		t.Fatal("missing Solo message ID capability on subscribe")
	}
	if initial.Event != "queue_state" || initial.Busy || initial.Status != "running" || initial.SandboxID != session.SandboxID {
		t.Fatalf("initial Solo queue state: %+v", initial)
	}
	const clientMessageID = "10bfcf5e-5007-4b56-a63b-daf75771598f"
	userMsgID := startM4SoloSocketTurn(t, hn, first, browserURI, clientMessageID)
	var active m4SoloSocketCall
	select {
	case active = <-chatter.begin:
	case <-time.After(3 * time.Second):
		t.Fatal("original worker did not reach the Agent")
	}
	active.chunk("earlier ")
	seen := readM4SoloSocketACP(t, first)
	if seen.Data.Data.Update.Content.Text != "earlier " {
		t.Fatalf("first chunk = %+v", seen)
	}
	_ = first.Close()
	active.chunk("later")
	assertStaleSoloCursor(t, connect(plain, fmt.Sprintf("%s/chat?after=%d&streamId=previous", browserURI, seen.Seq), browserHeaders, ""), initial.StreamID)
	reconnected := connect(plain, fmt.Sprintf("%s/chat?after=%d&streamId=%s", browserURI, seen.Seq, initial.StreamID), browserHeaders, "")
	current := readM4SoloSocketFrame(t, reconnected)
	if !current.EchoesClientMessageID || current.ActiveItem.ClientMessageID != clientMessageID || current.UserMsgID != userMsgID {
		t.Fatalf("wrong reconnect correlation: %+v", current)
	}
	later := readM4SoloSocketFrame(t, reconnected)
	if current.Event != "queue_state" || !current.Busy || current.UserMsgID == "" || later.Seq != seen.Seq+1 || later.Type != "acp" || later.Data.Data.Update.Content.Text != "later" {
		t.Fatalf("wrong head and replay: %+v and %+v", current, later)
	}

	embedded := connect(drawer, drawerURI+"?after=invalid", withOrigin, "grasp-solo-embed")
	embeddedHead := readM4SoloSocketFrame(t, embedded)
	embeddedTurn := readM4SoloSocketACP(t, embedded)
	if embeddedHead.Event != "queue_state" || embeddedHead.UserMsgID != current.UserMsgID || embeddedTurn.Seq != later.Seq || embeddedTurn.Data.Data.Update.Content.Text != "earlier later" {
		t.Fatalf("wrong original drawer replay: %+v and %+v", embeddedHead, embeddedTurn)
	}
	assertM4SoloDrawerCannotCancel(t, embedded, active.ctx)
	assertUntaggedSoloQueue(t, hn, reconnected, session.ID)

	// Only the requester should reconnect. The original turn and both
	// waiters must survive a rejected stop until the owner tries again.
	rejectStop.Store(true)
	assertM4SoloCancelRetry(t, reconnected, userMsgID, func() *websocket.Conn {
		return connect(plain, browserURI+"/chat", browserHeaders, "")
	})
}

func assertStaleSoloCursor(t *testing.T, stale *websocket.Conn, streamID string) {
	t.Helper()
	if head := readM4SoloSocketFrame(t, stale); head.StreamID != streamID {
		t.Fatal("reconnect changed the active stream ID")
	}
	if replay := readM4SoloSocketACP(t, stale); replay.Data.Data.Update.Content.Text != "earlier later" {
		t.Fatalf("old cursor truncated new stream: %+v", replay)
	}
	_ = stale.Close()
}

func installM4SoloStopFailure(t *testing.T, hn *harness) *atomic.Bool {
	t.Helper()
	var rejectStop atomic.Bool
	if err := hn.db.Callback().Delete().Before("gorm:delete").Register("test:fail-cancel", func(tx *gorm.DB) {
		if tx.Statement.Schema != nil && tx.Statement.Schema.Name == "ChatPendingTurn" && rejectStop.Swap(false) {
			_ = tx.AddError(errors.New("temporary queue write failure"))
		}
	}); err != nil {
		t.Fatal(err)
	}
	return &rejectStop
}

func assertM4SoloCancelRetry(t *testing.T, conn *websocket.Conn, userMsgID string, reconnect func() *websocket.Conn) {
	t.Helper()
	if err := conn.WriteJSON(map[string]string{"type": "cancel"}); err != nil {
		t.Fatal(err)
	}
	_, _, err := conn.ReadMessage()
	var closed *websocket.CloseError
	if !errors.As(err, &closed) || closed.Code != websocket.CloseTryAgainLater || closed.Text != "cancel failed" {
		t.Fatalf("expected explicit cancel failure, got %v", err)
	}
	retry := reconnect()
	head := readM4SoloSocketFrame(t, retry)
	if !head.Busy || head.UserMsgID != userMsgID || len(head.Items) != 2 {
		t.Fatalf("rejected cancellation changed queue: %+v", head)
	}
	assertM4SoloBrowserCancel(t, retry, userMsgID)
}

func assertM4SoloBrowserCancel(t *testing.T, conn *websocket.Conn, userMsgID string) {
	t.Helper()
	if err := conn.WriteJSON(map[string]string{"type": "cancel"}); err != nil {
		t.Fatal(err)
	}
	for {
		terminal := readM4SoloSocketFrame(t, conn)
		if terminal.Event == "turn_done" {
			if !terminal.Interrupted || terminal.Waiting != 0 || terminal.UserMsgID != userMsgID {
				t.Fatalf("wrong browser terminal frame: %+v", terminal)
			}
			return
		}
	}
}

func assertUntaggedSoloQueue(t *testing.T, hn *harness, conn *websocket.Conn, id string) {
	t.Helper()
	w := hn.do(http.MethodPost, "/api/solo/sessions/"+id+"/turns", map[string]any{"text": "hold this turn"})
	if w.Code != http.StatusOK || strings.Contains(w.Body.String(), "userMsgId") {
		t.Fatalf("legacy submit: %d %s", w.Code, w.Body)
	}
	if err := hn.soloService().SendPreview(id, "admin", "hold this turn", nil, nil, nil); err != nil {
		t.Fatal(err)
	}
	for {
		frame := readM4SoloSocketFrame(t, conn)
		if frame.Event != "queue_state" || len(frame.Items) != 2 {
			continue
		}
		legacy, preview := frame.Items[0], frame.Items[1]
		if legacy.ID == "" || preview.ID == "" || legacy.ID == preview.ID || legacy.ClientMessageID != "" || preview.ClientMessageID != "" {
			t.Fatalf("legacy and shared turns must have distinct server IDs and no client ID: %+v", frame)
		}
		return
	}
}

func startM4SoloSocketTurn(t *testing.T, hn *harness, first *websocket.Conn, browserURI, clientMessageID string) string {
	t.Helper()
	if w := hn.do(http.MethodPost, browserURI+"/turns", map[string]any{"text": "invalid", "clientMessageId": "invalid"}); w.Code != http.StatusBadRequest {
		t.Fatalf("invalid client message ID: %d %s", w.Code, w.Body)
	}
	w := hn.do(http.MethodPost, browserURI+"/turns", map[string]any{"text": "hold this turn", "clientMessageId": clientMessageID})
	if w.Code != http.StatusOK {
		t.Fatalf("start resident turn: %d %s", w.Code, w.Body)
	}
	var accepted struct{ UserMsgID, Admission string }
	if err := json.Unmarshal(w.Body.Bytes(), &accepted); err != nil || accepted.UserMsgID == "" || accepted.UserMsgID == clientMessageID || accepted.Admission != "queue" {
		t.Fatalf("missing independent server message ID: %s", w.Body)
	}
	queued := readM4SoloSocketFrame(t, first)
	if queued.Event != "queue_state" || len(queued.Items) != 1 || queued.Items[0].ClientMessageID != clientMessageID || queued.Items[0].ID != accepted.UserMsgID {
		t.Fatalf("wrong queue correlation: %+v", queued)
	}
	for {
		frame := readM4SoloSocketFrame(t, first)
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
	t.Logf("SOLO_SOCKET invalid %s status=%d cache=%q", path, response.StatusCode, cacheControl)
}

type m4SoloSocketDenial struct {
	name, path, code, cacheControl string
	dialer                         *websocket.Dialer
	headers                        http.Header
	status                         int
}

func assertM4SoloSocketDenial(t *testing.T, serverURL string, denied m4SoloSocketDenial) {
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
	if denied.code == "embed_session_invalid" && value["error"] != "invalid_session" {
		t.Fatalf("%s: missing embed legacy error in %v", denied.name, value)
	}
	t.Logf("SOLO_SOCKET %s status=%d cache=%q body=%v", denied.name, denied.status, denied.cacheControl, value)
}

func assertM4SoloDrawerCannotCancel(t *testing.T, embedded *websocket.Conn, active context.Context) {
	t.Helper()
	if err := embedded.WriteJSON(map[string]string{"type": "cancel"}); err != nil {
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

type m4SoloSocketItem struct{ ID, ClientMessageID string }

type m4SoloSocketFrame struct {
	EchoesClientMessageID bool
	StreamID              string
	Items                 []m4SoloSocketItem
	Item                  m4SoloSocketItem
	ActiveItem            m4SoloSocketItem
	Seq                   int
	Type                  string
	Event                 string
	Status                string
	SandboxID             uint
	UserMsgID             string
	Busy                  bool
	Interrupted           bool
	Waiting               int
	Data                  struct {
		Data struct {
			Update struct{ Content struct{ Text string } }
		}
	}
}

func readM4SoloSocketFrame(t *testing.T, socket *websocket.Conn) m4SoloSocketFrame {
	t.Helper()
	var frame m4SoloSocketFrame
	if err := socket.ReadJSON(&frame); err != nil {
		t.Fatal(err)
	}
	return frame
}

func readM4SoloSocketACP(t *testing.T, socket *websocket.Conn) m4SoloSocketFrame {
	t.Helper()
	for {
		frame := readM4SoloSocketFrame(t, socket)
		if frame.Type == "acp" {
			return frame
		}
	}
}

type m4SoloSocketCall struct {
	ctx  context.Context
	send func(json.RawMessage)
}

func (c m4SoloSocketCall) chunk(text string) {
	c.send(json.RawMessage(fmt.Sprintf(`{"op":"event","opId":"original-turn","data":{"sessionId":"original-agent","type":"session_update","update":{"sessionUpdate":"agent_message_chunk","content":{"type":"text","text":%q}}}}`, text)))
}

type m4SoloSocketChatter struct{ begin chan m4SoloSocketCall }

func (c *m4SoloSocketChatter) ChatWithTimeout(ctx context.Context, _ uint, _ string, _ []models.PromptImage, _ time.Duration, _ *models.ChatExecution, onEvent func(json.RawMessage)) (*models.TokenUsage, models.TokenUsageByModel, error) {
	c.begin <- m4SoloSocketCall{ctx: ctx, send: onEvent}
	<-ctx.Done()
	return nil, nil, ctx.Err()
}

func (*m4SoloSocketChatter) Cancel(uint) {}

func seedSocketProject(t *testing.T, hn *harness) models.SoloSession {
	acp, port := sandboxtest.ACPServer(t)
	t.Cleanup(acp.Close)
	hn.fg.ACPPort = port
	project := "project-m4-solo-socket-session"
	sandbox := models.Sandbox{
		Name: "m4-solo-socket", ProjectID: &project, ProjectOwner: "admin", Token: "test-password", Host: "127.0.0.1", ACPPort: port,
		Purpose: models.SandboxPurposeSolo, Status: models.SandboxStatusRunning,
	}
	seedM4HTTPRows(t, hn, &sandbox)
	hn.fg.Seed(sandbox.Name)
	session := models.SoloSession{ID: "m4-solo-socket-session", ProjectID: project, SpaceID: "root", ChatID: "fixture-chat", UserID: "admin", SandboxID: sandbox.ID, Status: models.SoloStatusRunning}
	seedM4HTTPRows(t, hn, &session, &models.SoloSession{ID: "wrong-owner", UserID: "different-user", Status: models.SoloStatusRunning})
	t.Cleanup(func() { _ = hn.h.Solo.Cancel(session.ID, session.UserID) })
	return session
}
