package router

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"backend/internal/projectchat"
	"backend/internal/service"

	"github.com/gin-gonic/gin"
)

func TestActivityStaysOnPrivateWorkerSocket(t *testing.T) {
	gin.SetMode(gin.TestMode)
	chats := service.NewChatManager()
	defer chats.Close()
	api := New(&Dependencies{Chats: chats, WebRoot: t.TempDir()})
	for _, route := range api.Routes() {
		if route.Path == projectchat.ActivityPath || route.Path == "/api/runtime/activity" || route.Path == "/api/runtime/busy" {
			t.Fatalf("activity published on session API at %s", route.Path)
		}
	}
	worker := workerRouter(chats, []byte("test-worker"), "test-generation")
	for _, tc := range []struct {
		token, query string
		want         int
		body         string
	}{
		{"", "", http.StatusForbidden, ""},
		{"wrong", "", http.StatusForbidden, ""},
		{"wrong", "?idle=1", http.StatusForbidden, ""},
		{"test-worker", "", http.StatusOK, `{"busy":false}`},
		{"test-worker", "?idle=1", http.StatusOK, `{"releasable":true}`},
	} {
		req := httptest.NewRequest(http.MethodGet, projectchat.ActivityPath+tc.query, nil)
		req.Header.Set("X-Grasp-Worker", tc.token)
		res := httptest.NewRecorder()
		worker.ServeHTTP(res, req)
		if res.Code != tc.want || res.Body.String() != tc.body {
			t.Fatalf("activity%s returned %d %s, want %d %s", tc.query, res.Code, res.Body.String(), tc.want, tc.body)
		}
	}
}
