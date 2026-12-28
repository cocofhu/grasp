package router

import (
	"net/http"
	"net/http/httptest"
	"os"
	"testing"

	"github.com/gin-gonic/gin"

	"github.com/cocofhu/grasp/internal/databasetest"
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

// Even if an index is present, omitted pages must not reach the SPA fallback.
func TestCompiledEmbedEndpoints(t *testing.T) {
	t.Chdir(t.TempDir())
	if err := os.MkdirAll("web/dist", 0o750); err != nil {
		t.Fatal(err)
	}
	const index = "test-web-assets"
	if err := os.WriteFile("web/dist/index.html", []byte(index), 0o600); err != nil {
		t.Fatal(err)
	}
	h := &handlers.Handlers{}
	installPicker(t, h, databasetest.TemporarySQLite(t))
	r := newPlatform(h, nil)
	enabled := plugintest.Selected("web") && plugintest.Selected("page-harness")
	for _, page := range []string{"chat", "image", "demo", "artifacts"} {
		path := "/embed/sessions/test/" + page
		w := httptest.NewRecorder()
		r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, path, nil))
		if enabled && (page != "artifacts" || plugintest.Selected("artifact")) {
			if w.Code != http.StatusOK || w.Body.String() != index {
				t.Errorf("%s: got %d %q, want the embedded page", path, w.Code, w.Body)
			}
		} else if w.Code != http.StatusNotFound || w.Body.String() == index {
			t.Errorf("%s: got %d %q, want 404", path, w.Code, w.Body)
		}
	}
}
