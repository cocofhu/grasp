package router

import (
	"net/http/httptest"
	"testing"

	"github.com/cocofhu/grasp/internal/config"
	"github.com/cocofhu/grasp/plugins/http/handlers"

	"github.com/gin-gonic/gin"
)

func TestForwardedClientIPRequiresConfiguredPeer(t *testing.T) {
	gin.SetMode(gin.TestMode)
	previous := config.GetConfig()
	t.Cleanup(func() { config.StoreConfig(previous) })
	for _, tt := range []struct {
		name, remote, want string
		trusted            []string
	}{
		{name: "private network", remote: "172.19.0.42:8082", want: "172.19.0.42"},
		{name: "loopback", remote: "127.0.0.1:8082", want: "192.0.2.5"},
		{name: "configured proxy", remote: "172.19.0.42:8082", want: "192.0.2.5", trusted: []string{"172.19.0.42/32"}},
		{name: "disabled", remote: "127.0.0.1:8082", want: "127.0.0.1", trusted: []string{}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			config.StoreConfig(&config.Config{Server: config.ServerConfig{TrustedProxies: tt.trusted}})
			r := newPlatform(&handlers.Handlers{}, config.GetConfig)
			r.GET("/test-client", func(c *gin.Context) { c.String(200, "%s", c.ClientIP()) })
			req := httptest.NewRequest("GET", "/test-client", nil)
			req.RemoteAddr = tt.remote
			req.Header.Set("X-Forwarded-For", "192.0.2.5")
			response := httptest.NewRecorder()
			r.ServeHTTP(response, req)
			if response.Body.String() != tt.want {
				t.Fatalf("client IP = %q, want %q", response.Body.String(), tt.want)
			}
		})
	}
}

func TestNewBuildsAndCORS(t *testing.T) {
	gin.SetMode(gin.TestMode)
	// An empty Handlers is enough to register routes; we only hit endpoints
	// that don't dereference nil service fields (health, CORS preflight).
	r := New(&handlers.Handlers{}, config.GetConfig)
	if r == nil {
		t.Fatal("New returned nil")
	}

	// Health works without any services.
	w := httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest("GET", "/api/health", nil))
	if w.Code != 200 {
		t.Fatalf("health: %d", w.Code)
	}

	// CORS preflight is short-circuited with 204.
	w = httptest.NewRecorder()
	req := httptest.NewRequest("OPTIONS", "/api/health", nil)
	r.ServeHTTP(w, req)
	if w.Code != 204 {
		t.Fatalf("OPTIONS preflight = %d, want 204", w.Code)
	}
	if w.Header().Get("Access-Control-Allow-Origin") != "*" {
		t.Fatal("missing CORS header")
	}

	// SPA fallback for an unknown API path returns 404.
	w = httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest("GET", "/api/nope", nil))
	if w.Code != 404 {
		t.Fatalf("api 404 fallback = %d", w.Code)
	}
}
