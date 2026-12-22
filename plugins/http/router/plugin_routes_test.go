package router

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"

	"github.com/cocofhu/grasp/internal/config"
	"github.com/cocofhu/grasp/internal/plugin"
	"github.com/cocofhu/grasp/internal/plugintest"
	"github.com/cocofhu/grasp/plugins/http/handlers"
)

type routePlugin func(*plugin.Host) error

func (routePlugin) Name() string                    { return "demo" }
func (p routePlugin) Register(h *plugin.Host) error { return p(h) }

func pluginPlatform(t *testing.T, register routePlugin) *gin.Engine {
	t.Helper()
	gin.SetMode(gin.TestMode)
	host, err := plugin.Load(register)
	if err != nil {
		t.Fatal(err)
	}
	return newPlatform(&handlers.Handlers{Plugins: host}, func() *config.Config { return nil })
}

func TestPluginRoutesMount(t *testing.T) {
	reached := false
	r := pluginPlatform(t, func(h *plugin.Host) error {
		claimed := http.HandlerFunc(func(http.ResponseWriter, *http.Request) { reached = true })
		if plugintest.Selected("reference") {
			if err := h.Handle(http.MethodGet, "/api/conversations/references/search", claimed); err != nil {
				return err
			}
		}
		return h.Handle(http.MethodGet, "/api/plugins/demo/items/:id", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			_, _ = w.Write([]byte(r.PathValue("id")))
		}))
	})

	w := httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/api/conversations/references/search", nil))
	want := http.StatusNotFound
	if plugintest.Selected("reference") {
		want = http.StatusServiceUnavailable
	}
	if w.Code != want || reached {
		t.Fatalf("claimed route must run the core scope handler first: %d reached=%v", w.Code, reached)
	}
	w = httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/api/plugins/demo/items/42", nil))
	if w.Code != http.StatusOK || w.Body.String() != "42" {
		t.Fatalf("plugin route: %d %q", w.Code, w.Body)
	}
}

func TestUnclaimedReferenceRoutesAreAbsent(t *testing.T) {
	r := pluginPlatform(t, func(*plugin.Host) error { return nil })
	for _, route := range r.Routes() {
		if strings.Contains(route.Path, "/references/search") {
			t.Errorf("%s %s registered without a plugin", route.Method, route.Path)
		}
	}
}

func TestPluginRouteOutsideCoreRoutesPanics(t *testing.T) {
	defer func() {
		if recovered := recover(); recovered == nil || !strings.Contains(recovered.(string), "plugin demo handles GET /api/elsewhere") {
			t.Fatalf("panic = %v", recovered)
		}
	}()
	pluginPlatform(t, func(h *plugin.Host) error {
		return h.Handle(http.MethodGet, "/api/elsewhere", http.NotFoundHandler())
	})
}
