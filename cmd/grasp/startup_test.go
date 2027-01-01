package main

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/cocofhu/grasp/cmd/grasp/config"
	"github.com/cocofhu/grasp/cmd/grasp/serverschema"
	"github.com/cocofhu/grasp/internal/databasetest"
	"github.com/cocofhu/grasp/internal/databasetest/objecttest"
	"github.com/cocofhu/grasp/plugins/sandbox/gateway"
	"github.com/cocofhu/grasp/plugins/sandbox/gateway/sandboxtest"
)

func TestShutdownInterruptsRunnerDiscovery(t *testing.T) {
	var cfg config.Config
	cfg.Sandbox.CreateTimeoutSeconds = 300
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	done := make(chan error, 1)
	go func() { done <- waitSandboxGatewayReady(ctx, &cfg, &gateway.GatewayClient{}) }()
	cancel()
	select {
	case err := <-done:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("startup returned %v", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("runner wait ignored shutdown")
	}
}

func TestStartupRequiresConfigWatcher(t *testing.T) {
	var node serverNode
	path := filepath.Join(t.TempDir(), "missing", "config.yaml")
	err := node.serve(t.Context(), &config.Config{}, path, &http.Server{})
	if !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("expected missing configuration directory error, got %v", err)
	}
}

func TestCanceledStartupSkipsRuntime(t *testing.T) {
	process, cancel := context.WithCancel(t.Context())
	cancel()
	var node serverNode
	if err := node.serve(process, &config.Config{}, "", &http.Server{}); err != nil || node.app.Load() != nil {
		t.Fatalf("canceled startup did not exit cleanly: %v", err)
	}
}

// Run the generated service graph against a real installation and the
// supplied Runner HTTP endpoint. Wait for node teardown before closing storage.
func serveTestNode(t *testing.T, client *gateway.GatewayClient) (*serverNode, context.CancelCauseFunc, <-chan error) {
	t.Helper()
	root := t.TempDir()
	cfg := &config.Config{}
	cfg.Database = databasetest.SQLite(filepath.Join(root, "installation.db"))
	cfg.Storage.S3 = databasetest.S3Server(t)
	cfg.Sandbox.SSHKeyPath = objecttest.SSHKey(t)

	return serveConfiguredTestNode(t, client, root, cfg)
}

func serveConfiguredTestNode(t *testing.T, client *gateway.GatewayClient, root string, cfg *config.Config) (*serverNode, context.CancelCauseFunc, <-chan error) {
	useTestRedis(t)
	t.Helper()
	var options serviceInputs
	options.Storage.Schema = serverschema.New()
	components, release, err := openServices(t.Context(), cfg, options)
	if err != nil {
		t.Fatal(err)
	}
	process, cancel := context.WithCancelCause(t.Context())
	node := &serverNode{gateway: client, services: components}
	done := make(chan error, 1)
	go func() {
		defer close(done)
		done <- node.serve(process, cfg, filepath.Join(root, "config.yaml"), &http.Server{})
	}()
	t.Cleanup(func() {
		cancel(nil)
		select {
		case <-done:
		case <-time.After(5 * time.Second):
			t.Fatal("node leaked after cancellation")
		}
		if err := client.Close(); err != nil {
			t.Error(err)
		}
		if err := release(context.WithoutCancel(t.Context())); err != nil {
			t.Error(err)
		}
	})
	return node, cancel, done
}

func TestShutdownInterruptsStartupInventory(t *testing.T) {
	for _, tc := range []struct {
		name  string
		cause error
	}{{"signal", nil}, {"listener failure", errors.New("listener failed")}} {
		t.Run(tc.name, func(t *testing.T) {
			started, interrupted, unblock := make(chan struct{}), make(chan struct{}), make(chan struct{})
			var first sync.Once
			runner := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path != "/api/v1/sandboxes" {
					http.NotFound(w, r)
					return
				}
				first.Do(func() {
					close(started)
					select {
					case <-r.Context().Done():
						close(interrupted)
					case <-unblock:
					}
				})
				_, _ = w.Write([]byte(`{"sandboxes":[]}`))
			}))
			t.Cleanup(runner.Close)
			node, cancel, done := serveTestNode(t, sandboxtest.Client(runner.URL, ""))
			defer close(unblock)
			select {
			case <-started:
			case err := <-done:
				t.Fatalf("node stopped before inventory: %v", err)
			case <-time.After(5 * time.Second):
				t.Fatal("inventory did not start")
			}
			cancel(tc.cause)
			select {
			case <-interrupted:
			case <-time.After(2 * time.Second):
				t.Fatal("startup inventory kept waiting after cancellation")
			}
			select {
			case err := <-done:
				if !errors.Is(err, tc.cause) {
					t.Fatalf("node stopped with %v, want %v", err, tc.cause)
				}
			case <-time.After(5 * time.Second):
				t.Fatal("node did not roll back startup")
			}
			if node.app.Load() != nil {
				t.Fatal("published the application after startup was canceled")
			}
		})
	}
}

func TestShutdownDrainsPublishedNode(t *testing.T) {
	node, cancel, done := serveTestNode(t, sandboxtest.New(t).Client())
	timeout := time.After(5 * time.Second)
	for node.app.Load() == nil {
		select {
		case err := <-done:
			t.Fatalf("startup failed: %v", err)
		case <-timeout:
			t.Fatal("application was not published")
		case <-time.After(time.Millisecond):
		}
	}
	published := *node.app.Load()
	cancel(nil)
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("published node did not drain")
	}
	// A handler retained by a connection must observe the drain fence.
	response := httptest.NewRecorder()
	published.ServeHTTP(response, httptest.NewRequest(http.MethodPost, "/api/auth/login", nil))
	if response.Code != http.StatusServiceUnavailable {
		t.Fatalf("request passed the drain fence: %d", response.Code)
	}
}
