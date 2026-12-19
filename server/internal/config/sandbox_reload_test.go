package config

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/fsnotify/fsnotify"
)

func TestSandboxRuntimeConfigReload(t *testing.T) {
	defer StoreConfig(GetConfig())
	path := filepath.Join(t.TempDir(), "config.yaml")
	if err := os.WriteFile(path, []byte("sandbox:\n  private_endpoints: true\n  sandbox_create_timeout_seconds: 1800\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("GRASP_SANDBOX_PRIVATE_ENDPOINTS", "false")
	t.Setenv("GRASP_SANDBOX_RUNTIME_BUNDLE", "  /opt/runtime.tgz  ")
	t.Setenv("GRASP_SANDBOX_CREATE_TIMEOUT_SEC", "2100")
	if err := Load(path); err != nil {
		t.Fatal(err)
	}
	live := GetConfig()
	if live.Sandbox.PrivateEndpoints || live.SandboxRuntimeBundle() != "/opt/runtime.tgz" || live.SandboxCreateTimeout() != 35*time.Minute {
		t.Fatal("sandbox environment overrides did not take precedence")
	}

	t.Setenv("GRASP_SANDBOX_PRIVATE_ENDPOINTS", "invalid")
	if _, err := Reload(path); err == nil || !strings.Contains(err.Error(), "GRASP_SANDBOX_PRIVATE_ENDPOINTS") {
		t.Fatalf("expected private endpoint validation error, got %v", err)
	}
	if GetConfig() != live {
		t.Fatal("a rejected reload replaced the live configuration")
	}

	t.Setenv("GRASP_SANDBOX_PRIVATE_ENDPOINTS", "")
	t.Setenv("GRASP_SANDBOX_RUNTIME_BUNDLE", "")
	t.Setenv("GRASP_SANDBOX_CREATE_TIMEOUT_SEC", "")
	next, err := Reload(path)
	if err != nil {
		t.Fatal(err)
	}
	if !next.Sandbox.PrivateEndpoints || next.SandboxRuntimeBundle() != DefaultSandboxRuntimeBundle || next.SandboxCreateTimeout() != 30*time.Minute {
		t.Fatal("clearing the overrides did not restore the file settings and default bundle")
	}
}

func TestSandboxWatcherRestartCancelsPendingReload(t *testing.T) {
	defer StoreConfig(GetConfig())
	path := filepath.Join(t.TempDir(), "config.yaml")
	t.Setenv("GRASP_SANDBOX_RUNTIME_BUNDLE", "/opt/next.tgz")
	live := &Config{}
	StoreConfig(live)
	newFn, addFn, closeFn := watcherNewFn, watcherAddFn, watcherCloseFn
	defer func() { watcherNewFn, watcherAddFn, watcherCloseFn = newFn, addFn, closeFn }()

	synctest.Test(t, func(t *testing.T) {
		var watcher Watcher
		defer watcher.Stop()
		watcherNewFn = func() (*fsnotify.Watcher, error) { return nil, os.ErrPermission }
		if err := watcher.Start(t.Context(), path); !errors.Is(err, os.ErrPermission) {
			t.Fatalf("expected watcher start failure, got %v", err)
		}

		events := make(chan fsnotify.Event)
		var opened, closed int
		watcherNewFn = func() (*fsnotify.Watcher, error) {
			opened++
			return &fsnotify.Watcher{Events: events}, nil
		}
		watcherAddFn = func(*fsnotify.Watcher, string) error { return nil }
		watcherCloseFn = func(*fsnotify.Watcher) error { closed++; return nil }
		start := func() {
			t.Helper()
			if err := watcher.Start(t.Context(), path); err != nil {
				t.Fatal(err)
			}
		}
		start()
		start()
		events <- fsnotify.Event{Name: path, Op: fsnotify.Write}
		synctest.Wait()
		watcher.Stop()
		synctest.Wait()
		time.Sleep(2 * time.Second)
		if opened != 1 || closed != 1 || GetConfig() != live {
			t.Fatalf("stopped watcher reopened or reloaded: opened=%d closed=%d", opened, closed)
		}

		start()
		events <- fsnotify.Event{Name: path, Op: fsnotify.Create}
		time.Sleep(2 * time.Second)
		if got := GetConfig().SandboxRuntimeBundle(); got != "/opt/next.tgz" {
			t.Fatalf("restarted watcher did not apply the runtime bundle, got %q", got)
		}
	})
}
