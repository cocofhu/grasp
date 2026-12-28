package handlers

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"

	"github.com/cocofhu/grasp/plugins/conversation/notification"
	notificationapi "github.com/cocofhu/grasp/plugins/conversation/notification/api"
	notificationschema "github.com/cocofhu/grasp/plugins/conversation/notification/schema"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/sessionstate"
	conversation "github.com/cocofhu/grasp/plugins/conversation/records/api/storage"
	conversationschema "github.com/cocofhu/grasp/plugins/conversation/records/schema"
	conversationroutes "github.com/cocofhu/grasp/plugins/conversation/routes"
	"github.com/cocofhu/grasp/plugins/http/mount"
	identityapi "github.com/cocofhu/grasp/plugins/identity/accounts/api"
	identityfixtures "github.com/cocofhu/grasp/plugins/identity/accounts/fixtures"
)

func setupNotificationHandler(t *testing.T) (*gin.Engine, *gorm.DB) {
	t.Helper()
	gin.SetMode(gin.TestMode)
	db, err := gorm.Open(sqlite.Open(filepath.Join(t.TempDir(), "h.db")), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if err := db.AutoMigrate(
		&notificationschema.NotificationRead{},
		&notificationschema.NotificationBaseline{},
		&conversationschema.Conversation{},
		identityfixtures.SessionTable(),
	); err != nil {
		t.Fatal(err)
	}
	svc := notification.New(db, conversation.NewRecords(db))
	return notificationRouter(svc), db
}

func notificationRouter(svc notificationapi.Service) *gin.Engine {
	r := gin.New()
	api := r.Group("/api", func(c *gin.Context) {
		if username := c.GetHeader("X-Test-User"); username != "" {
			c.Set("auth_session", &identityapi.Session{Username: username})
		}
	})
	conversationroutes.Mount(mount.Groups{API: api, Conversation: api.Group("/conversations/:id")}, &Handlers{}, conversationroutes.Inputs{Notifications: svc})
	return r
}

func TestNotificationHandlersIsolationAndMarkAll(t *testing.T) {
	r, db := setupNotificationHandler(t)
	start := time.Date(2026, 8, 10, 12, 0, 0, 0, time.UTC)
	for i, session := range []conversationschema.Conversation{
		{ID: "r1", UserID: "alice", Title: "one", Status: sessionstate.Closed},
		{ID: "r2", UserID: "alice", Title: "two", Status: sessionstate.Error},
		{ID: "r3", UserID: "bob", Title: "private", Status: sessionstate.Closed},
	} {
		session.CreatedAt, session.UpdatedAt = start, start.Add(time.Duration(i+1)*time.Minute)
		if err := db.Create(&session).Error; err != nil {
			t.Fatal(err)
		}
	}
	if err := db.Create(&notificationschema.NotificationBaseline{
		Username:  "alice",
		EnabledAt: time.Date(2020, 1, 1, 0, 0, 0, 0, time.UTC),
		CreatedAt: time.Date(2020, 1, 1, 0, 0, 0, 0, time.UTC),
	}).Error; err != nil {
		t.Fatal(err)
	}

	req := httptest.NewRequest(http.MethodPost, "/api/notifications/read", bytes.NewBufferString(`{"sessionId":"r1"}`))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Test-User", "alice")
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("alice mark: %d %s", w.Code, w.Body.String())
	}

	req2 := httptest.NewRequest(http.MethodGet, "/api/notifications", nil)
	req2.Header.Set("X-Test-User", "bob")
	w2 := httptest.NewRecorder()
	r.ServeHTTP(w2, req2)
	if w2.Code != http.StatusOK {
		t.Fatalf("bob get: %d %s", w2.Code, w2.Body.String())
	}
	var bob struct {
		Items []notificationapi.Item `json:"items"`
	}
	if err := json.Unmarshal(w2.Body.Bytes(), &bob); err != nil {
		t.Fatal(err)
	}
	if len(bob.Items) != 1 || bob.Items[0].SessionID != "r3" {
		t.Fatalf("another account in Bob's inbox: %+v", bob.Items)
	}
	for _, it := range bob.Items {
		if it.Unread {
			t.Fatalf("bob first GET must be history: %+v", it)
		}
	}

	req3 := httptest.NewRequest(http.MethodGet, "/api/notifications", nil)
	req3.Header.Set("X-Test-User", "alice")
	w3 := httptest.NewRecorder()
	r.ServeHTTP(w3, req3)
	var alice struct {
		Items []notificationapi.Item `json:"items"`
	}
	if err := json.Unmarshal(w3.Body.Bytes(), &alice); err != nil {
		t.Fatal(err)
	}
	if len(alice.Items) != 2 {
		t.Fatalf("wrong account scope: %+v", alice.Items)
	}
	var aUnread, bUnread bool
	for _, it := range alice.Items {
		if want := map[string]string{"r1": "completed", "r2": "failed"}[it.SessionID]; it.Status != want || want == "" {
			t.Fatalf("notification %s has status %q, expected %q", it.SessionID, it.Status, want)
		}
		if it.SessionID == "r1" {
			aUnread = it.Unread
		}
		if it.SessionID == "r2" {
			bUnread = it.Unread
		}
	}
	if aUnread || !bUnread {
		t.Fatalf("alice=%+v", alice.Items)
	}

	req4 := httptest.NewRequest(http.MethodPost, "/api/notifications/read-all", nil)
	req4.Header.Set("X-Test-User", "alice")
	w4 := httptest.NewRecorder()
	r.ServeHTTP(w4, req4)
	if w4.Code != http.StatusOK {
		t.Fatalf("mark-all: %d %s", w4.Code, w4.Body.String())
	}
	req5 := httptest.NewRequest(http.MethodGet, "/api/notifications", nil)
	req5.Header.Set("X-Test-User", "alice")
	w5 := httptest.NewRecorder()
	r.ServeHTTP(w5, req5)
	if err := json.Unmarshal(w5.Body.Bytes(), &alice); err != nil {
		t.Fatal(err)
	}
	for _, it := range alice.Items {
		if it.Unread {
			t.Fatalf("after mark-all still unread: %+v", it)
		}
	}
}

func TestNotificationRouteErrors(t *testing.T) {
	r, _ := setupNotificationHandler(t)
	const read = "/api/notifications/read"
	for _, tc := range []struct {
		name              string
		router            http.Handler
		user, body        string
		status            int
		code, id, message string
	}{
		{"offline", notificationRouter(nil), "", "{}", 503, "notifications_unavailable", "Conversation.NotificationsUnavailable", "notifications unavailable"},
		{"no session", r, "", "{}", 401, "authentication_required", "Kernel.Unauthorized", "unauthorized"},
		{"blank account", r, "  ", "{}", 401, "authentication_required", "Kernel.Unauthorized", "unauthorized"},
		{"invalid JSON", r, "alice", "{", 400, "invalid_request_body", "Kernel.InvalidRequestBody", "invalid request body"},
		{"missing session ID", r, "alice", "{}", 400, "notification_session_required", "Conversation.NotificationSessionRequired", "sessionId required"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w := doJSON(tc.router, http.MethodPost, read, tc.user, tc.body)
			var response struct{ Code, ID, Message string }
			if err := json.Unmarshal(w.Body.Bytes(), &response); err != nil || w.Code != tc.status ||
				response.Code != tc.code || response.ID != tc.id || response.Message != tc.message {
				t.Fatalf("unexpected notification response: %d %s", w.Code, w.Body)
			}
		})
	}
}
