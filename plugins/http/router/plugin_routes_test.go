package router

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"

	"github.com/cocofhu/grasp/internal/plugintest"
	"github.com/cocofhu/grasp/plugins/http/handlers"
)

func TestCompiledReferenceEndpointsWithoutServices(t *testing.T) {
	gin.SetMode(gin.TestMode)
	r := newPlatform(&handlers.Handlers{}, nil)
	for path, owner := range map[string]string{
		"/api/conversations/references/search":    "reference",
		"/api/conversations/id/references/search": "reference",
		"/mcp/sessions/id/references/ref":         "reference/artifact",
	} {
		w := httptest.NewRecorder()
		r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, path, nil))
		want := http.StatusNotFound
		if plugintest.Selected(owner) {
			want = http.StatusServiceUnavailable
		}
		if w.Code != want {
			t.Fatalf("%s got %d want %d", path, w.Code, want)
		}
	}
}
