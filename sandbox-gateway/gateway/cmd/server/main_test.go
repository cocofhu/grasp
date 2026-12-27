package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"sandbox-gateway/internal/api"
	"sandbox-gateway/internal/config"
	"sandbox-gateway/internal/dbtest"
)

func TestMainRejectsPreviousDatabaseBeforeOpeningE2BState(t *testing.T) {
	if filename := os.Getenv("GRASP_GATEWAY_STARTUP_TEST_CONFIG"); filename != "" {
		os.Args = []string{"sandbox-gateway", "-config", filename}
		main()
		os.Exit(0)
	}
	dir := t.TempDir()
	_, db := dbtest.Postgres(t)
	if _, err := db.Exec(t.Context(), "CREATE TABLE previous (id INTEGER PRIMARY KEY)"); err != nil {
		t.Fatal(err)
	}
	state := filepath.Join(dir, "previous-state")
	if err := os.Mkdir(state, 0700); err != nil {
		t.Fatal(err)
	}
	journal := filepath.Join(state, "old-guest.json")
	if err := os.WriteFile(journal, []byte("previous recovery journal"), 0600); err != nil {
		t.Fatal(err)
	}
	filename := filepath.Join(dir, "gateway.json")
	input := (`{"driver":"e2b","e2b":{"apiURL":"https://api.example","apiKey":"synthetic-provider-key","templates":{"approved-image":{"templateID":"prepared-template","cpuCores":2,"memoryMB":3072,"diskGi":20}}}}`)
	if err := os.WriteFile(filename, []byte(input), 0600); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestMainRejectsPreviousDatabaseBeforeOpeningE2BState$")
	cmd.Env = append(os.Environ(), "SBGW_CONTROL_ADDR=127.0.0.1:8090", "SBGW_REDIS_URL=redis://unused.invalid", "SBGW_BOOTSTRAP_URL=http://pool.invalid", "SBGW_BOOTSTRAP_SOURCE=http://reader.invalid", "SBGW_BOOTSTRAP_ADDR=127.0.0.1:8091", "SBGW_POOL_ID=local", "SBGW_RUNNER_ADDR=127.0.0.1:8093", "SBGW_RUNNER_URL=wss://example.com/runner", "SBGW_API_KEYS="+strings.Repeat("x", 40), "GRASP_GATEWAY_STARTUP_TEST_CONFIG="+filename)
	output, err := cmd.CombinedOutput()
	if err == nil || !strings.Contains(string(output), "an empty sandbox-gateway database is required") {
		t.Fatalf("startup did not reject the previous database: %v, %s", err, output)
	}
	if _, err := os.Stat(filepath.Join(state, ".lock")); !os.IsNotExist(err) {
		t.Fatal("startup touched the previous recovery state")
	}
}

func TestDefaultConfigPathUsesMountedFileOnly(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "config.yaml")
	if got := defaultConfigPath(file); got != "" {
		t.Fatalf("missing file selected: %q", got)
	}
	if got := defaultConfigPath(dir); got != "" {
		t.Fatalf("directory selected: %q", got)
	}
	if err := os.WriteFile(file, []byte("driver: docker\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if got := defaultConfigPath(file); got != file {
		t.Fatalf("mounted file ignored: %q", got)
	}
}

func TestDockerDoesNotAcceptSharedControl(t *testing.T) {
	for _, tc := range []struct {
		driver, addr, redis string
		ok                  bool
	}{
		{"docker", "", "", false},
		{"docker", "127.0.0.1:0", "redis://localhost", false},
		{"kubernetes", "", "redis://localhost", false},
		{"e2b", "", "redis://localhost", false},
		{"e2b", ":65536", "redis://localhost", false},
		{"docker", ":8090", "redis://localhost", false},
		{"docker", "127.0.0.1:8090", "", false},
		{"docker", "[::1]:8090", "redis://localhost", true},
		{"docker", "0.0.0.0:8090", "redis://localhost", false},
		{"docker", "10.0.0.1:8090", "redis://localhost", false},
		{"docker", "127.0.0.1:8090", "redis://localhost", true},
		{"docker", "", "redis://localhost", false},
		{"kubernetes", ":8090", "redis://localhost", true},
		{"e2b", ":8090", "redis://localhost", true},
	} {
		if err := validateControlListener(tc.driver, tc.addr, tc.redis, ""); (err == nil) != tc.ok {
			t.Errorf("control listener %+v: %v", tc, err)
		}
	}
}

func TestRejectStateKeyWithoutCoordination(t *testing.T) {
	if err := validateControlListener("docker", "127.0.0.1:8090", "redis://localhost", "key"); err == nil {
		t.Fatal("Docker accepted an unused state key")
	}
	for _, backend := range []string{"docker", "kubernetes"} {
		if err := validateControlListener(backend, "127.0.0.1:8090", "", "key"); err == nil {
			t.Fatal(backend, "accepted unused key")
		}
	}
}

func TestReadinessRechecksLifetimeAfterDependencyProbe(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	h := controlHandler(ctx, func(context.Context) error {
		cancel()
		return nil
	}, http.NotFoundHandler())
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/readyz", nil))
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatal("reported ready after shutdown began")
	}
}

func TestControlProbesDuringDrain(t *testing.T) {
	ctx, stop := context.WithCancel(t.Context())
	defer stop()
	var failure error
	router := api.NewControlRouter(api.NewHandler(nil), &config.Config{Driver: "kubernetes", Kubernetes: &config.KubernetesConfig{}})
	h := controlHandler(ctx, func(context.Context) error { return failure }, router)
	check := func(path string, want int) {
		t.Helper()
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
		if rec.Code != want {
			t.Fatalf("GET %s: %d, want %d", path, rec.Code, want)
		}
		if path == "/healthz" {
			var body struct{ Driver, Status string }
			if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil || body.Driver != "kubernetes" || body.Status != "ok" {
				t.Fatalf("invalid health response during drain: %q", rec.Body.String())
			}
		}
	}
	check("/healthz", 200)
	check("/readyz", 200)
	check("/unknown", 404)
	failure = context.DeadlineExceeded
	check("/readyz", 503)
	check("/healthz", 200)
	failure = nil
	stop()
	check("/api/v1/capabilities", 503)
	check("/readyz", 503)
	check("/healthz", 200)
}

func TestDirectHealthPreservesDriverDiscovery(t *testing.T) {
	for _, cfg := range []*config.Config{
		{Driver: "kubernetes", Kubernetes: &config.KubernetesConfig{}},
		{Driver: "e2b", E2B: &config.E2BConfig{}},
	} {
		router := api.NewControlRouter(api.NewHandler(nil), cfg)
		direct := controlHandler(t.Context(), func(context.Context) error { return nil }, router)
		for _, handler := range []http.Handler{router, direct} {
			rec := httptest.NewRecorder()
			handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/healthz", nil))
			var body struct{ Driver, Status string }
			if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil || rec.Code != 200 || body.Driver != cfg.Driver || body.Status != "ok" {
				t.Errorf("%s: driver discovery failed: %d %q", cfg.Driver, rec.Code, rec.Body.String())
			}
		}
	}
}

func TestDockerRejectsReplicas(t *testing.T) {
	for _, key := range []string{"SBGW_REPLICA_ORIGINS", "SBGW_REPLICA_ID"} {
		t.Run(key, func(t *testing.T) {
			t.Setenv(key, "unexpected")
			if validateControlListener("docker", "127.0.0.1:8090", "redis://unused.invalid", "") == nil {
				t.Fatal("Docker accepted a replica setting")
			}
		})
	}
}
