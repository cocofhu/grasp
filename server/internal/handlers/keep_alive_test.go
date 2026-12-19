package handlers_test

import (
	"encoding/json"
	"net/http"
	"testing"

	"github.com/cocofhu/grasp/internal/models"
	"github.com/cocofhu/grasp/internal/repositories"
	solosession "github.com/cocofhu/grasp/internal/soloflow/session"
)

func TestSoloKeepAliveEndpoint(t *testing.T) {
	hn := newHarness(t)
	hn.h.Solo = solosession.NewSoloService(hn.db, nil, hn.h.Agents, repositories.New(hn.db, nil, nil))
	for _, row := range []models.SoloSession{
		{ID: "live", UserID: "admin", Status: models.SoloStatusStopped},
		{ID: "closed", UserID: "admin", Status: models.SoloStatusClosed},
		{ID: "other", UserID: "bob", Status: models.SoloStatusRunning},
	} {
		if err := hn.db.Create(&row).Error; err != nil {
			t.Fatal(err)
		}
	}
	res := hn.do(http.MethodPut, "/api/solo/sessions/live/keep-alive", map[string]bool{"keepAlive": true})
	var view struct {
		KeepAlive bool `json:"keepAlive"`
	}
	if res.Code != http.StatusOK || json.Unmarshal(res.Body.Bytes(), &view) != nil || !view.KeepAlive {
		t.Fatalf("enable: %d %s", res.Code, res.Body)
	}
	var row models.SoloSession
	hn.db.First(&row, "id = ?", "live")
	if !row.KeepAlive || row.Status != models.SoloStatusStopped {
		t.Fatalf("policy must persist without waking the environment: %+v", row)
	}
	if res := hn.do(http.MethodPut, "/api/solo/sessions/live/keep-alive", map[string]any{}); res.Code != http.StatusBadRequest {
		t.Fatalf("missing value: %d %s", res.Code, res.Body)
	}
	if res := hn.do(http.MethodPut, "/api/solo/sessions/closed/keep-alive", map[string]bool{"keepAlive": true}); res.Code != http.StatusConflict {
		t.Fatalf("closed: %d %s", res.Code, res.Body)
	}
	if res := hn.do(http.MethodPut, "/api/solo/sessions/other/keep-alive", map[string]bool{"keepAlive": true}); res.Code != http.StatusNotFound {
		t.Fatalf("other user's session: %d %s", res.Code, res.Body)
	}
}
