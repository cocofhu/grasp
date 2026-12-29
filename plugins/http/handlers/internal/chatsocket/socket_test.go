package chatsocket

import (
	"errors"
	"net"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/gorilla/websocket"

	"github.com/cocofhu/grasp/kernel/lifecycle"
	turnqueue "github.com/cocofhu/grasp/plugins/conversation/queue"
)

// An idle subscriber receives no messages or removal notification. Its
// connection and writer must still be released when renewal fails.
func TestProjectChatIdleSubscriberLosesAccess(t *testing.T) {
	revoked, released := make(chan struct{}), make(chan struct{})
	socket := Socket{
		Tickers: &lifecycle.Tickers{},
		Renew: func() bool {
			select {
			case <-revoked:
				return false
			default:
				return true
			}
		},
		Unsubscribe: sync.OnceFunc(func() { close(released) }),
		Pump: func(_ *websocket.Conn, _ <-chan turnqueue.Event, write func(any) error, _ <-chan time.Time, _ <-chan struct{}) {
			if err := write("ready"); err != nil {
				t.Errorf("write: %v", err)
			}
			<-released
		},
		Write: func(c *websocket.Conn, frame any) error { return c.WriteJSON(frame) },
	}
	router := gin.New()
	router.GET("/chat", socket.Serve)
	server := httptest.NewServer(router)
	defer server.Close()
	conn, response, err := websocket.DefaultDialer.DialContext(t.Context(), "ws"+strings.TrimPrefix(server.URL, "http")+"/chat", nil)
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	defer conn.Close()
	if err := conn.SetReadDeadline(time.Now().Add(10 * time.Second)); err != nil {
		t.Fatal(err)
	}
	var first string
	if err := conn.ReadJSON(&first); err != nil || first != "ready" {
		t.Fatalf("first frame %q: %v", first, err)
	}
	close(revoked)
	_, _, err = conn.ReadMessage()
	var transport net.Error
	if err == nil || errors.As(err, &transport) && transport.Timeout() {
		t.Fatalf("expected server disconnect, got %v", err)
	}
	select {
	case <-released:
	case <-time.After(2 * time.Second):
		t.Fatal("subscriber not released")
	}
}
