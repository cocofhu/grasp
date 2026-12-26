package main

import (
	"context"
	"encoding/json"
	"net"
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
	cmd.Env = append(os.Environ(), "SBGW_CONTROL_ADDR=127.0.0.1:8090", "SBGW_BOOTSTRAP_URL=http://pool.invalid", "SBGW_BOOTSTRAP_SOURCE=http://reader.invalid", "SBGW_BOOTSTRAP_ADDR=127.0.0.1:8091", "GRASP_RUNNER_ID=local", "GRASP_RUNNER_SERVERS=https://example.com", "SBGW_API_KEYS="+strings.Repeat("x", 40), "GRASP_GATEWAY_STARTUP_TEST_CONFIG="+filename)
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
		{"docker", "127.0.0.1:0", "", false},
		{"kubernetes", "", "redis://localhost", false},
		{"e2b", "", "redis://localhost", false},
		{"e2b", ":65536", "redis://localhost", false},
		{"docker", ":8090", "", false},
		{"docker", "127.0.0.1:8090", "", true},
		{"docker", "[::1]:8090", "", true},
		{"docker", "0.0.0.0:8090", "", false},
		{"docker", "10.0.0.1:8090", "", false},
		{"docker", "127.0.0.1:8090", "redis://localhost", false},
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
	for _, backend := range []string{"docker", "kubernetes"} {
		if err := validateControlListener(backend, "127.0.0.1:8090", "", "key"); err == nil {
			t.Fatal(backend, "accepted unused key")
		}
	}
}

func TestLocalControlProbe(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	server := httptest.NewServer(controlHandler(ctx, func(context.Context) error { return nil }, http.NotFoundHandler()))
	defer server.Close()
	addr := server.Listener.Addr().String()
	if err := probeControl(addr); err != nil {
		t.Fatal(err)
	}
	cancel()
	if err := probeControl(addr); err == nil {
		t.Fatal("draining gateway is ready")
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
	failure = nil
	stop()
	check("/readyz", 503)
	check("/healthz", 200)
}

type observedListener struct {
	net.Listener
	closed chan struct{}
}

func (l *observedListener) Close() error {
	err := l.Listener.Close()
	close(l.closed)
	return err
}
func TestControlShutdownFinishesInflightRequest(t *testing.T) {
	tcp, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	l := &observedListener{Listener: tcp, closed: make(chan struct{})}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	done := make(chan error, 1)
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		cancel()
		select {
		case <-l.closed:
			w.WriteHeader(http.StatusNoContent)
		case <-r.Context().Done():
			t.Error("request interrupted by shutdown")
		}
	})
	go func() { done <- serveControl(ctx, l, handler) }()
	client := http.Client{Timeout: 5 * time.Second}
	req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, "http://"+l.Addr().String()+"/active", nil)
	if err != nil {
		t.Fatal(err)
	}
	resp, err := client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusNoContent {
		t.Fatal(resp.StatusCode)
	}
	if err := <-done; err != nil {
		t.Fatal(err)
	}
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
