package session

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"strconv"
	"sync/atomic"
	"testing"

	"github.com/gorilla/websocket"

	"github.com/cocofhu/grasp/internal/databasetest"
	"github.com/cocofhu/grasp/internal/plugintest"
	"github.com/cocofhu/grasp/link"
	agentapi "github.com/cocofhu/grasp/plugins/agent/catalog/api"
	turnqueue "github.com/cocofhu/grasp/plugins/conversation/queue"
	conversationapi "github.com/cocofhu/grasp/plugins/conversation/records/api"
	messageapi "github.com/cocofhu/grasp/plugins/conversation/records/api/message"
	"github.com/cocofhu/grasp/plugins/sandbox/gateway"
	"github.com/cocofhu/grasp/plugins/sandbox/gateway/sandboxtest"
	"github.com/cocofhu/grasp/plugins/usage/api/usageinput"
)

func enableRetryDeltas(t *testing.T, s *Service) bool {
	t.Helper()
	cache := plugintest.OpenQueueRedis(t, databasetest.RedisURL(), rand.Text())
	if cache == nil {
		return false
	}
	s.runtime = s.newConversationRuntime(s.runtime.PendingStore().WithDeltas(cache), turnqueue.NewExecutionRecords(s.db).Interrupted)
	t.Cleanup(s.StopQueueEdits)
	return true
}

type retryGuest struct {
	*recoveringGuest
	attempts int
	addr     *net.TCPAddr
}

func (g *retryGuest) ResumeTurn(ctx context.Context, row conversationapi.ChatBinding, _ agentapi.Agent, id string, _ *messageapi.ChatExecution, on func(json.RawMessage)) (*usageinput.Report, error) {
	g.attempts++
	c := gateway.NewACPClient("127.0.0.1", g.addr.Port).WithPassword("fixture").WithChatID(row.ChatID)
	defer c.Close()
	c.WithTurnDialer(func(ctx context.Context, _ string) (net.Conn, error) {
		return (&net.Dialer{}).DialContext(ctx, "tcp", g.addr.String())
	})
	if _, err := c.ResumeTurn(gateway.WithWorkerGeneration(ctx, "fixture"), id, on); err != nil {
		return nil, err
	}
	return g.wait(ctx, row.ChatID, id)
}

// Drive the actual observer and publication barrier, including the retry
// after a failed SQL insert. The second socket only has the missing suffix.
func retryEndpoint(t *testing.T, partial bool, failAt, copies int) *net.TCPAddr {
	t.Helper()
	op := link.TurnOperation("request")
	var events []any
	for range copies {
		events = append(events, conversationChunk(op, "agent_message_chunk", "recovered"))
	}
	events = append(events, map[string]any{"op": "event", "opId": op, "data": map[string]string{"type": "prompt_done", "stopReason": "end_turn"}})
	log := sandboxtest.TurnEvents(events...)
	origin, _ := sandboxtest.ACPServer(t)
	t.Cleanup(origin.Close)
	var attempts atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/login" {
			origin.Config.Handler.ServeHTTP(w, r)
			return
		}
		attempt := attempts.Add(1)
		want := 0
		if attempt == 2 && partial {
			want = copies
			if failAt > 0 {
				want = failAt - 1
			}
		}
		q := r.URL.Query()
		if attempt > 2 || r.URL.Path != link.TurnObservePath || q.Get("operation") != op || q.Get("after") != strconv.Itoa(want) {
			t.Errorf("invalid attempt %d: %s", attempt, r.URL)
			w.WriteHeader(http.StatusConflict)
			return
		}
		up := websocket.Upgrader{}
		c, err := up.Upgrade(w, r, nil)
		if err != nil {
			t.Error(err)
			return
		}
		defer func() { _ = c.Close() }()
		snapshot := sandboxtest.TurnSnapshot(r, nil)
		if attempt == 2 {
			snapshot["eventLog"] = log[want:]
		} else if partial {
			snapshot["eventLog"] = log[:copies]
		}
		if err := c.WriteJSON(snapshot); err != nil {
			t.Error(err)
		}
	}))
	t.Cleanup(srv.Close)
	return srv.Listener.Addr().(*net.TCPAddr)
}
