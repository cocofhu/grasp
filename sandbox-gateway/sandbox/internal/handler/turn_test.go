package handler

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"backend/internal/service"

	"github.com/gin-gonic/gin"
	"github.com/gorilla/websocket"

	"github.com/cocofhu/grasp/link"
)

func TestTurnControlNeedsOriginalWorkerAndMatchingOperation(t *testing.T) {
	chats := service.NewSessionManager("chat")
	t.Cleanup(chats.Close)
	r := gin.New()
	r.GET(link.TurnStartPath, Turn(chats, "worker-a"))
	r.GET(link.TurnObservePath, Turn(chats, "worker-a"))
	srv := httptest.NewServer(r)
	t.Cleanup(srv.Close)
	op := link.TurnOperation("head")
	dial := func(path, gen string) (*websocket.Conn, *http.Response, error) {
		target := "ws" + strings.TrimPrefix(srv.URL, "http") + path + "?chat=chat&after=0&epoch=2&operation=" + url.QueryEscape(op)
		c, resp, err := websocket.DefaultDialer.Dial(target, http.Header{"X-Grasp-Generation": {gen}})
		if err == nil {
			t.Cleanup(func() { _ = c.Close() })
			_ = c.SetReadDeadline(time.Now().Add(5 * time.Second))
		}
		return c, resp, err
	}
	if _, resp, err := dial(link.TurnObservePath, ""); err == nil || resp == nil || resp.StatusCode != http.StatusBadRequest {
		t.Fatal("unbound observation")
	}
	c, _, err := dial(link.TurnStartPath, "worker-a")
	if err != nil {
		t.Fatal(err)
	}
	if err = c.WriteJSON(map[string]any{"op": link.TurnStart, "opId": link.TurnOperation("other"), "epoch": 2, "text": "input"}); err != nil {
		t.Fatal(err)
	}
	if _, _, err = c.ReadMessage(); err == nil {
		t.Fatal("acknowledged wrong operation")
	}
	c, _, err = dial(link.TurnObservePath, "worker-a")
	if err != nil {
		t.Fatal(err)
	}
	var f link.TurnReceipt
	if err = c.ReadJSON(&f); err != nil || f.Op != link.TurnRetired || f.OpID != op || f.Epoch != 2 || f.Generation != "worker-a" || f.ChatID != "chat" {
		t.Fatal("did not fence delayed launch on original worker", err)
	}
}
