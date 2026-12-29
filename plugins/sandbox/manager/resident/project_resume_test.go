package resident

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/websocket"

	agentapi "github.com/cocofhu/grasp/plugins/agent/catalog/api"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/message"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/sessionstate"
	"github.com/cocofhu/grasp/plugins/sandbox/gateway"
	"github.com/cocofhu/grasp/plugins/sandbox/gateway/sandboxtest"
	sandboxops "github.com/cocofhu/grasp/plugins/sandbox/manager"
)

// A reconnect receives a snapshot even if the model finished while the
// server was offline. No write, bind or prompt is allowed during recovery.
func recoverySocket(t *testing.T) int {
	t.Helper()
	mux := http.NewServeMux()
	mux.HandleFunc("POST /api/login", func(w http.ResponseWriter, _ *http.Request) {
		http.SetCookie(w, &http.Cookie{Name: "agentchat_session", Value: "observer", Path: "/", HttpOnly: true, Secure: true})
		w.WriteHeader(http.StatusOK)
	})
	mux.HandleFunc("GET /api/turn/observe", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("chat") != "a" || r.Header.Get("X-Grasp-Chat") == "" {
			t.Error("missing chat binding")
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		up := websocket.Upgrader{}
		conn, err := up.Upgrade(w, r, nil)
		if err != nil {
			t.Error(err)
			return
		}
		defer func() { _ = conn.Close() }()
		var events []map[string]any
		for _, id := range []string{gateway.TurnOperation("other"), gateway.TurnOperation("known")} {
			events = append(events, map[string]any{"op": "event", "turnSeq": 1, "opId": id, "data": map[string]string{"type": "prompt_begin"}}, map[string]any{"op": "event", "turnSeq": 2, "opId": id, "data": map[string]string{"type": "prompt_done", "stopReason": "end_turn"}})
		}
		if err = conn.WriteJSON(sandboxtest.TurnSnapshot(r, events)); err != nil {
			t.Error(err)
			return
		}
		if _, _, err = conn.ReadMessage(); err == nil {
			t.Error("recovery attempted to write to the provider")
		}
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return srv.Listener.Addr().(*net.TCPAddr).Port
}

func TestProjectObserverFindsOnlyTheOriginalTurn(t *testing.T) {
	f := newStopFixture(t)
	row := f.row(t)
	guest := f.recovery(t)
	f.fg.SetEndpoints(guest.Name, map[string]string{"session": (&net.TCPAddr{IP: net.IPv4(127, 0, 0, 1), Port: recoverySocket(t)}).String(), "ssh": "127.0.0.1:2222"})
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()
	defer f.sbx.disconnectSessions(row.SandboxID)
	agent := agentapi.Agent{Name: row.AgentName}
	execution := &message.ChatExecution{AgentName: row.AgentName, ModelID: "chosen"}
	var events strings.Builder
	observe := func(turn string) error {
		_, err := f.sbx.ResumeTurn(gateway.WithExecution(gateway.WithWorkerGeneration(ctx, "prior"), turn, 2), fixtureBinding(&row), agent, turn, execution, func(raw json.RawMessage) { events.Write(raw) })
		return err
	}
	if err := observe(""); err == nil {
		t.Fatal("empty operation admitted")
	}
	if err := observe("missing"); !errors.Is(err, gateway.ErrResumePending) || f.sbx.SessionClient(row.ID) != nil {
		t.Fatalf("missing operation: %v", err)
	}
	if err := observe("known"); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(events.String(), gateway.TurnOperation("known")) || strings.Contains(events.String(), gateway.TurnOperation("other")) {
		t.Fatal("replayed another turn")
	}
	client := f.sbx.SessionClient(row.ID)
	if client == nil || client.Execution() == nil || client.Execution().ModelID != execution.ModelID || client.Execution().AgentName != row.AgentName || client.SessionID() != "native" {
		t.Fatal("lost original execution metadata")
	}
	if err := observe("known"); err == nil || client != f.sbx.SessionClient(row.ID) {
		t.Fatal("second observer displaced the original connection")
	}
}

func TestProjectObserverCannotReviveClosedOrStaleChat(t *testing.T) {
	f := newStopFixture(t)
	row := f.row(t)
	ctx := t.Context()
	agent := agentapi.Agent{Name: row.AgentName}
	old := fixtureBinding(&row)
	if err := f.db.Model(&row).Update("chat_id", "replacement-worker").Error; err != nil {
		t.Fatal(err)
	}
	if _, err := f.sbx.ResumeTurn(gateway.WithExecution(gateway.WithWorkerGeneration(ctx, "prior"), "known", 2), old, agent, "known", nil, nil); err == nil {
		t.Fatal("admitted expired grant")
	}
	fresh := f.row(t)
	if err := f.db.Model(&fresh).Update("status", sessionstate.Closed).Error; err != nil {
		t.Fatal(err)
	}
	if _, err := f.sbx.ResumeTurn(gateway.WithExecution(gateway.WithWorkerGeneration(ctx, "prior"), "known", 2), fixtureBinding(&fresh), agent, "known", nil, nil); err == nil {
		t.Fatal("admitted closed chat")
	}
	if f.sbx.SessionClient(row.ID) != nil {
		t.Fatal("observer reopened a worker")
	}
}

// A running operation has already resolved its model. The saved selection
// may still be empty (use defaults) or may describe the following prompt.
func TestProjectObserverKeepsAppliedRoute(t *testing.T) {
	for _, selection := range []string{"", "next"} {
		name := "default"
		if selection != "" {
			name = "changed"
		}
		t.Run(name, func(t *testing.T) {
			f := newStopFixture(t)
			row := f.row(t)
			guest := f.recovery(t)
			f.fg.SetEndpoints(guest.Name, map[string]string{"session": (&net.TCPAddr{IP: net.IPv4(127, 0, 0, 1), Port: recoverySocket(t)}).String(), "ssh": "127.0.0.1:2222"})
			defer f.sbx.disconnectSessions(row.SandboxID)
			agent := agentapi.Agent{Name: row.AgentName}
			execution := &message.ChatExecution{AgentName: row.AgentName, ConfigurationID: "original", ModelID: "chosen"}
			applied := fixtureBinding(&row)
			applied.CurrentConfigurationID, applied.CurrentModelID = execution.ConfigurationID, execution.ModelID
			applied.CurrentReasoningEffort, applied.CurrentServiceTier = "high", "fast"
			if err := f.db.Model(&row).Updates(map[string]any{
				"current_configuration_id": selection, "current_model_id": selection,
				"current_reasoning_effort": "", "current_service_tier": "",
			}).Error; err != nil {
				t.Fatal(err)
			}
			ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
			defer cancel()
			if _, err := f.sbx.BindChat(ctx, applied, agent, "high"); !errors.Is(err, sandboxops.ErrChatSelectionChanged) {
				t.Fatalf("new prompt must re-resolve its selection: %v", err)
			}
			_, err := f.sbx.ResumeTurn(gateway.WithExecution(gateway.WithWorkerGeneration(ctx, "prior"), "known", 2), applied, agent, "known", execution, func(json.RawMessage) {})
			if err != nil {
				t.Fatal(err)
			}
			client := f.sbx.SessionClient(row.ID)
			if client == nil || client.Execution() == nil || client.Execution().ModelID != execution.ModelID || client.Execution().ConfigurationID != execution.ConfigurationID {
				t.Fatal("resumed the wrong model or configuration")
			}
			if saved := f.row(t); saved.CurrentModelID != selection || saved.CurrentConfigurationID != selection {
				t.Fatal("recovery rewrote the next selection")
			}
		})
	}
}

// A peer may have handled an entire turn since this node last observed the chat.
// Both an idle socket and a socket lost while idle must yield to a newer lease.
func TestProjectObserverReplacesOnlyIdleOlderEpoch(t *testing.T) {
	t.Run("idle", func(t *testing.T) { checkIdleObserverReplacement(t, false) })
	t.Run("disconnected", func(t *testing.T) { checkIdleObserverReplacement(t, true) })
}

func checkIdleObserverReplacement(t *testing.T, disconnected bool) {
	t.Helper()
	f := newStopFixture(t)
	row := f.row(t)
	guest := f.recovery(t)
	f.fg.SetEndpoints(guest.Name, map[string]string{"session": (&net.TCPAddr{IP: net.IPv4(127, 0, 0, 1), Port: recoverySocket(t)}).String(), "ssh": "127.0.0.1:2222"})
	defer f.sbx.disconnectSessions(row.SandboxID)
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	agent := agentapi.Agent{Name: row.AgentName}
	observe := func(id string, epoch int64, onEvent func(json.RawMessage)) error {
		_, err := f.sbx.ResumeTurn(gateway.WithExecution(gateway.WithWorkerGeneration(ctx, "prior"), id, epoch), fixtureBinding(&row), agent, id, nil, onEvent)
		return err
	}
	if err := observe("other", 2, nil); err != nil {
		t.Fatal(err)
	}
	prior := f.sbx.SessionClient(row.ID)
	if prior == nil || prior.InFlightOpID() != "" {
		t.Fatal("expected an idle observer")
	}
	if disconnected {
		prior.Close()
	}
	for _, epoch := range []int64{1, 2} {
		if err := observe("known", epoch, nil); !errors.Is(err, gateway.ErrResumePending) || prior != f.sbx.SessionClient(row.ID) {
			t.Fatalf("epoch %d displaced existing observer: %v", epoch, err)
		}
	}
	// During snapshot replay the new reader has yet to publish an
	// in-flight turn. A competing observer must still be excluded.
	var events int
	if err := observe("known", 4, func(json.RawMessage) {
		events++
		current := f.sbx.SessionClient(row.ID)
		if err := observe("other", 5, nil); !errors.Is(err, gateway.ErrResumePending) || current != f.sbx.SessionClient(row.ID) {
			t.Fatalf("observer replaced during replay: %v", err)
		}
	}); err != nil {
		t.Fatal(err)
	}
	current := f.sbx.SessionClient(row.ID)
	if events != 2 || current == nil || current == prior || prior.IsConnected() {
		t.Fatalf("failed to replace idle observer, replayed %d events", events)
	}
	f.sbx.detachSession(row.ID, prior)
	if current != f.sbx.SessionClient(row.ID) {
		t.Fatal("stale cleanup detached the replacement")
	}
}
