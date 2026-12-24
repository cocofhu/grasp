package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"sandbox-gateway/internal/config"

	"github.com/gin-gonic/gin"
)

func TestCapabilitiesReportGatewayOwnedDefaultImage(t *testing.T) {
	for _, backend := range []string{"docker", "kubernetes", "e2b"} {
		cfg, _ := config.DefaultForDriver(backend)
		switch backend {
		case "docker":
			cfg.Docker.Image = "registry.test/universal-sandbox:docker"
			cfg.Docker.Profiles = map[string]config.ProfileConfig{"gpu": {Image: "registry.test/gpu:1"}}
		case "kubernetes":
			cfg.Kubernetes.Image = "registry.test/universal-sandbox:k8s"
		case "e2b":
			cfg.E2B.DefaultTemplate = "universal-sandbox:e2b"
		}
		recorder := httptest.NewRecorder()
		ctx, _ := gin.CreateTestContext(recorder)
		gatewayCapabilities(cfg)(ctx)
		var caps struct {
			Driver       string                          `json:"driver"`
			DefaultImage string                          `json:"defaultImage"`
			Profiles     map[string]config.ProfileConfig `json:"profiles"`
			Transport    *string                         `json:"transport"`
			Capabilities struct {
				GuardedFileStop bool `json:"guardedFileStop"`
			} `json:"capabilities"`
		}
		if err := json.Unmarshal(recorder.Body.Bytes(), &caps); err != nil {
			t.Fatal(err)
		}
		if caps.Driver != backend || caps.DefaultImage != cfg.DefaultImage() || caps.DefaultImage == "" || caps.Profiles == nil || caps.Transport != nil {
			t.Fatalf("%s capabilities: %s", backend, recorder.Body.String())
		}
		if caps.Capabilities.GuardedFileStop != (backend == "docker" || backend == "kubernetes") {
			t.Fatalf("%s file stop capabilities: %s", backend, recorder.Body.String())
		}
		if backend == "docker" && caps.Profiles["gpu"].Image != "registry.test/gpu:1" {
			t.Fatalf("docker profiles: %+v", caps.Profiles)
		}
	}
}

func TestCapabilitiesUseV1Authentication(t *testing.T) {
	anonymous, _, _ := testRouter(t, nil)
	w := httptest.NewRecorder()
	anonymous.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/api/v1/capabilities", nil))
	if w.Code != http.StatusOK {
		t.Fatalf("anonymous capabilities=%d body=%s", w.Code, w.Body.String())
	}
	keyed, _, _ := testRouter(t, []string{"synthetic-key"})
	for key, status := range map[string]int{"": 401, "wrong": 401, "synthetic-key": 200} {
		w := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodGet, "/api/v1/capabilities", nil)
		if key != "" {
			req.Header.Set("Authorization", "Bearer "+key)
		}
		keyed.ServeHTTP(w, req)
		if w.Code != status {
			t.Errorf("key %q: status %d want %d", key, w.Code, status)
		}
	}
}

func TestEnvironmentProfileResolvesImageAndRejectsUnknownOrConflictingInput(t *testing.T) {
	router, _, svc := testRouter(t, []string{"synthetic-transport-key"})
	server := httptest.NewServer(router)
	defer server.Close()
	for body, status := range map[string]int{`{"profile":"missing"}`: 400, `{"profile":"universal","image":"wrong"}`: 400, `{"profile":"universal"}`: 202} {
		req, _ := http.NewRequest(http.MethodPost, server.URL+"/api/v1/sandboxes", strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Authorization", "Bearer synthetic-transport-key")
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		var sb struct {
			Image string `json:"image"`
		}
		_ = json.NewDecoder(resp.Body).Decode(&sb)
		_ = resp.Body.Close()
		if resp.StatusCode != status {
			t.Fatalf("%s: %d want %d", body, resp.StatusCode, status)
		}
		if status == 202 && sb.Image != "approved-environment" {
			t.Fatalf("profile image: %s", sb.Image)
		}
	}
	waitSettled(t, svc)
}
