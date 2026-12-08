package handlers_test

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/cocofhu/grasp/internal/models"
	"github.com/cocofhu/grasp/internal/notification"
	"github.com/cocofhu/grasp/internal/run"
)

func TestM4NotificationHTTPContract(t *testing.T) {
	hn := newHarness(t)
	contract := newM4HTTPContract(t, hn)
	const path = "/api/notifications"

	contract.request("unavailable_list", http.MethodGet, path, nil, http.StatusServiceUnavailable)
	contract.request("unavailable_mark_read", http.MethodPost, path+"/read", map[string]any{"runId": "sentinel"}, http.StatusServiceUnavailable)
	contract.request("unavailable_mark_all", http.MethodPost, path+"/read-all", nil, http.StatusServiceUnavailable)
	hn.h.Notifications = notification.New(hn.db, run.New(hn.db))

	anonymous := httptest.NewRecorder()
	hn.r.ServeHTTP(anonymous, httptest.NewRequest(http.MethodGet, path, nil))
	contract.record("anonymous_list", anonymous, http.StatusUnauthorized)
	foreign := httptest.NewRequest(http.MethodPost, path+"/read-all", nil)
	foreign.Header.Set("Origin", "http://other.example.com")
	foreign.AddCookie(&http.Cookie{Name: "cf_session", Value: hn.cookie})
	denied := httptest.NewRecorder()
	hn.r.ServeHTTP(denied, foreign)
	contract.record("cross_origin_mark_all", denied, http.StatusForbidden)

	contract.request("first_empty_list", http.MethodGet, path, nil, http.StatusOK)
	var created models.NotificationBaseline
	if err := hn.db.First(&created, "username = ?", "admin").Error; err != nil {
		t.Fatal(err)
	}
	if created.EnabledAt.IsZero() || !created.EnabledAt.Equal(created.CreatedAt) {
		t.Fatalf("first access baseline = %+v", created)
	}
	stamp := time.Date(2026, time.August, 10, 12, 0, 0, 0, time.UTC)
	if err := hn.db.Model(&created).Updates(map[string]any{"enabled_at": stamp, "created_at": stamp}).Error; err != nil {
		t.Fatal(err)
	}
	seedM4HTTPRows(t, hn,
		&models.Run{ID: "at-baseline", Status: models.RunStatusCompleted, StartedAt: stamp.Add(-time.Second), DurationSec: 1},
		&models.Run{ID: "later-a", Status: models.RunStatusCompleted, StartedAt: stamp.Add(time.Second), DurationSec: 2, WorkflowName: " ship "},
		&models.Run{ID: "later-z", Status: models.RunStatusFailed, CreatedAt: stamp.Add(2 * time.Second), DurationSec: 1, Title: " waiting ", WorkflowName: " ship "},
		&models.Run{ID: "unfinished", Status: models.RunStatusRunning, StartedAt: stamp.Add(4 * time.Second)},
		&models.Run{ID: "cancelled", Status: models.RunStatusCancelled, StartedAt: stamp.Add(5 * time.Second)},
	)
	contract.request("list_with_history_and_tie", http.MethodGet, path, nil, http.StatusOK)
	contract.request("unread_filter_and_second_page", http.MethodGet, path+"?filter=%20UNREAD%20&page=2&pageSize=1", nil, http.StatusOK)
	contract.request("read_filter", http.MethodGet, path+"?filter=read", nil, http.StatusOK)
	contract.request("bad_filters_and_pagination_default", http.MethodGet, path+"?filter=other&page=bad&pageSize=-2", nil, http.StatusOK)
	contract.request("past_end_empty_page", http.MethodGet, path+"?page=10&pageSize=3", nil, http.StatusOK)

	malformed := httptest.NewRequest(http.MethodPost, path+"/read", strings.NewReader(`{"runId":`))
	malformed.Header.Set("Content-Type", "application/json")
	malformed.AddCookie(&http.Cookie{Name: "cf_session", Value: hn.cookie})
	badRequest := httptest.NewRecorder()
	hn.r.ServeHTTP(badRequest, malformed)
	contract.record("malformed_mark_read", badRequest, http.StatusBadRequest)
	contract.request("missing_run_id", http.MethodPost, path+"/read", map[string]any{"runId": "  "}, http.StatusBadRequest)
	contract.request("mark_read", http.MethodPost, path+"/read", map[string]any{"runId": " later-a "}, http.StatusOK)
	assertReadRows := func(want ...string) []models.NotificationRead {
		t.Helper()
		var rows []models.NotificationRead
		if err := hn.db.Order("run_id").Find(&rows, "username = ?", "admin").Error; err != nil {
			t.Fatal(err)
		}
		if len(rows) != len(want) {
			t.Fatalf("read rows = %+v, want %v", rows, want)
		}
		for i, row := range rows {
			if row.RunID != want[i] || row.ReadAt.IsZero() {
				t.Fatalf("read row = %+v, want %q", row, want[i])
			}
		}
		return rows
	}
	first := assertReadRows("later-a")
	contract.request("mark_read_twice", http.MethodPost, path+"/read", map[string]any{"runId": "later-a"}, http.StatusOK)
	second := assertReadRows("later-a")
	if second[0].ID != first[0].ID || !second[0].ReadAt.Equal(first[0].ReadAt) {
		t.Fatalf("duplicate mark replaced original read row: %+v, %+v", first[0], second[0])
	}
	contract.request("mark_unknown_id", http.MethodPost, path+"/read", map[string]any{"runId": "orphan"}, http.StatusOK)
	assertReadRows("later-a", "orphan")
	contract.request("after_mark_read", http.MethodGet, path+"?filter=unread", nil, http.StatusOK)
	contract.request("mark_all", http.MethodPost, path+"/read-all", nil, http.StatusOK)
	assertReadRows("later-a", "later-z", "orphan")
	contract.request("mark_all_twice", http.MethodPost, path+"/read-all", nil, http.StatusOK)
	assertReadRows("later-a", "later-z", "orphan")
	contract.request("after_mark_all", http.MethodGet, path+"?filter=unread", nil, http.StatusOK)
	var after models.NotificationBaseline
	if err := hn.db.First(&after, "username = ?", "admin").Error; err != nil {
		t.Fatal(err)
	}
	if !after.EnabledAt.Equal(stamp) || !after.CreatedAt.Equal(stamp) {
		t.Fatalf("later activity reset baseline: %+v", after)
	}

	contract.assertGolden("notification_m4_contract.json")
}
