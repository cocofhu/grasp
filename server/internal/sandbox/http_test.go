package sandbox

import (
	"context"
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/cocofhu/grasp/internal/lang"
)

func httpHostPort(t *testing.T, srv *httptest.Server) (string, int) {
	t.Helper()
	addr := srv.Listener.Addr().(*net.TCPAddr)
	return "127.0.0.1", addr.Port
}

// eventLogServer serves the ws connect handshake (with an embedded eventLog and
// paging metadata) plus GET /api/events for older turns.
func eventLogServer(t *testing.T, eventLog []map[string]any, totalTurns int, hasMore bool, pageStatus int) (string, int) {
	t.Helper()
	mux := http.NewServeMux()
	handleTestLogin(mux)
	mux.HandleFunc("/ws", func(w http.ResponseWriter, r *http.Request) {
		conn, err := testUpgrader.Upgrade(w, r, nil)
		if err != nil {
			return
		}
		defer conn.Close()
		for {
			_, _, err := conn.ReadMessage()
			if err != nil {
				return
			}
			_ = conn.WriteJSON(map[string]any{
				"op": "connected", "sessionId": "log-sess",
				"eventLog": eventLog, "totalTurns": totalTurns, "hasMoreTurns": hasMore,
			})
		}
	})
	mux.HandleFunc("/api/events", func(w http.ResponseWriter, r *http.Request) {
		if pageStatus != http.StatusOK {
			w.WriteHeader(pageStatus)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"events":  []map[string]any{{"type": "session_update", "update": map[string]any{"sessionUpdate": "agent_message_chunk", "content": map[string]any{"text": "older "}}}},
			"hasMore": false,
		})
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	addr := srv.Listener.Addr().(*net.TCPAddr)
	return "127.0.0.1", addr.Port
}

func chunkEvent(text string) map[string]any {
	return map[string]any{"type": "session_update",
		"update": map[string]any{"sessionUpdate": "agent_message_chunk", "content": map[string]any{"text": text}}}
}

func TestEventLogRawWithPaging(t *testing.T) {
	log := []map[string]any{chunkEvent("recent")}
	h, p := eventLogServer(t, log, 60, true, http.StatusOK)
	frames, sess, err := NewEventLogReader(h, p, testBridgePassword).Raw(context.Background())
	if err != nil {
		t.Fatalf("Raw: %v", err)
	}
	if sess != "log-sess" {
		t.Errorf("session = %q", sess)
	}
	// The older page is prepended to the recent turn.
	if len(frames) != 2 || !strings.Contains(string(frames[0]), "older") || !strings.Contains(string(frames[1]), "recent") {
		t.Errorf("frames = %s", frames)
	}
}

func TestEventLogRawPagingErrorIsPartial(t *testing.T) {
	log := []map[string]any{chunkEvent("recent")}
	h, p := eventLogServer(t, log, 60, true, http.StatusInternalServerError)
	frames, _, err := NewEventLogReader(h, p, testBridgePassword).Raw(context.Background())
	if err != nil {
		t.Fatalf("Raw: %v", err)
	}
	if len(frames) != 1 || !strings.Contains(string(frames[0]), "recent") {
		t.Errorf("partial frames = %s", frames)
	}
}

func TestFetchEventLogDialError(t *testing.T) {
	if _, _, err := FetchEventLogLastTurnWithPassword(context.Background(), lang.ZH, "127.0.0.1", 1, testBridgePassword); err == nil {
		t.Error("expected dial error")
	}
	if _, _, err := NewEventLogReader("127.0.0.1", 1, testBridgePassword).Raw(context.Background()); err == nil {
		t.Error("expected raw dial error")
	}
}
