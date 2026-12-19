package handlers_test

import (
	"net/http"
	"testing"

	"github.com/cocofhu/grasp/internal/models"
	"github.com/cocofhu/grasp/internal/repositories"
	solosession "github.com/cocofhu/grasp/internal/soloflow/session"
)

func TestSoloSteerEndpoints(t *testing.T) {
	hn := newHarness(t)
	hn.h.Solo = solosession.NewSoloService(hn.db, nil, hn.h.Agents, repositories.New(hn.db, nil, nil))
	if err := hn.db.Create(&models.SoloSession{ID: "stopped", UserID: "admin", Status: models.SoloStatusStopped}).Error; err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{"/api/solo/sessions/missing/queue/t1/steer", "/api/solo/sessions/stopped/queue/t1/steer"} {
		if res := hn.do(http.MethodPost, path, nil); res.Code != http.StatusNotFound {
			t.Fatalf("%s: %d %s", path, res.Code, res.Body)
		}
	}
	res := hn.do(http.MethodPost, "/api/solo/sessions/missing/turns", map[string]any{"text": "x", "steer": true})
	if res.Code != http.StatusNotFound {
		t.Fatalf("steered send to a missing session: %d %s", res.Code, res.Body)
	}
}
