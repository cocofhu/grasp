package router

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"

	"github.com/cocofhu/grasp/internal/config"
	"github.com/cocofhu/grasp/internal/plugintest"
	"github.com/cocofhu/grasp/plugins/http/handlers"
)

func TestCompiledReferenceEndpointsRequireConversation(t *testing.T) {
	gin.SetMode(gin.TestMode)
	r := newPlatform(&handlers.Handlers{}, func() *config.Config { return nil })
	for _, path := range []string{"/api/conversations/references/search", "/api/conversations/id/references/search"} {
		w := httptest.NewRecorder()
		r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, path, nil))
		want := http.StatusNotFound
		if plugintest.Selected("reference") {
			want = http.StatusServiceUnavailable
		}
		if w.Code != want {
			t.Fatalf("%s got %d want %d", path, w.Code, want)
		}
	}
}
