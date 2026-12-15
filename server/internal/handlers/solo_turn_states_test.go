package handlers_test

import (
	"encoding/json"
	"maps"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/cocofhu/grasp/internal/models"
	"github.com/cocofhu/grasp/internal/soloflow/session"
)

func assertTurnStates(t *testing.T, w *httptest.ResponseRecorder, want map[string]string) {
	t.Helper()
	var result struct{ TurnStates map[string]string }
	if w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &result) != nil || !maps.Equal(result.TurnStates, want) {
		t.Fatalf("turn states status=%d got=%v want=%v", w.Code, result.TurnStates, want)
	}
}

func TestSoloTurnStates(t *testing.T) {
	hn := newHarness(t)
	hn.h.Solo = session.NewSoloService(hn.db, hn.sandboxService(), hn.h.Agents, nil)
	const id = "turn-states"
	const url = "/api/solo/sessions/" + id
	seedM4HTTPRows(t, hn, &models.SoloSession{ID: id, UserID: "admin", Status: models.SoloStatusRunning}, &models.SoloSession{ID: "another", UserID: "someone", Status: models.SoloStatusRunning},
		&models.SoloMessage{SessionID: id, ID: "a", Role: models.SoloMessageRoleUser},
		&models.SoloMessage{SessionID: id, ID: "reply:a", TurnID: "a", Role: models.SoloMessageRoleAssistant, Status: models.SoloMessageStatusOK},
		&models.SoloMessage{SessionID: id, ID: "b", Role: models.SoloMessageRoleUser, Status: models.SoloMessageStatusFailed},
		&models.SoloMessage{SessionID: id, ID: "reply:b", TurnID: "b", Role: models.SoloMessageRoleAssistant},
		&models.SoloMessage{SessionID: id, ID: "reply:c", TurnID: "c", Role: models.SoloMessageRoleAssistant, Status: models.SoloMessageStatusStopped},
		&models.SoloMessage{SessionID: id, ID: "reply:d", TurnID: "d", Role: models.SoloMessageRoleAssistant},
		&models.SoloMessage{SessionID: "another", ID: "other", Role: models.SoloMessageRoleUser, Status: models.SoloMessageStatusFailed})
	assertTurnStates(t, hn.do(http.MethodGet, url+"?turnId=a&turnId=b&turnId=c&turnId=d&turnId=other", nil), map[string]string{"a": "succeeded", "b": "failed", "c": "stopped", "d": "recorded", "other": "absent"})
	if w := hn.do(http.MethodGet, "/api/solo/sessions/another?turnId=other", nil); w.Code != http.StatusNotFound {
		t.Fatalf("other user: %d", w.Code)
	}
	for _, query := range []string{"?turnId=", "?turnId=" + strings.Repeat("x", 192), "?turnId=x" + strings.Repeat("&turnId=x", 32)} {
		if w := hn.do(http.MethodGet, url+query, nil); w.Code != http.StatusBadRequest {
			t.Fatalf("invalid request: %d", w.Code)
		}
	}
}
