package config

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/fsnotify/fsnotify"
)

func TestIsInotifyLimitError(t *testing.T) {
	cases := []struct {
		err  error
		want bool
	}{
		{errors.New("inotify_init: too many open files"), true},
		{errors.New("EMFILE: no inotify instances available"), true},
		{errors.New("Too Many Open Files"), true},
		{errors.New("no such file or directory"), false},
		{errors.New("permission denied"), false},
		{nil, false},
	}
	for _, tc := range cases {
		if got := isInotifyLimitError(tc.err); got != tc.want {
			t.Errorf("isInotifyLimitError(%v) = %v, want %v", tc.err, got, tc.want)
		}
	}
}

func TestWatchAndReloadPollingFallback(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.yaml")
	if err := os.WriteFile(path, []byte("sandbox:\n  max_sandboxes: 1\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := Load(path); err != nil {
		t.Fatal(err)
	}

	origNew := watcherNewFn
	origAdd := watcherAddFn
	t.Cleanup(func() {
		watcherNewFn = origNew
		watcherAddFn = origAdd
	})

	t.Run("newWatcher EMFILE", func(t *testing.T) {
		watcherNewFn = func() (*fsnotify.Watcher, error) {
			return nil, errors.New("fsnotify.NewWatcher: too many open files (EMFILE)")
		}
		watcherAddFn = origAdd

		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()

		reloaded := make(chan struct{}, 1)
		if err := WatchAndReload(ctx, path, func(old, new_ *Config) {
			select {
			case reloaded <- struct{}{}:
			default:
			}
		}); err != nil {
			t.Fatalf("watch: %v", err)
		}

		time.Sleep(100 * time.Millisecond)
		if err := os.WriteFile(path, []byte("sandbox:\n  max_sandboxes: 9\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		select {
		case <-reloaded:
			if GetConfig().Sandbox.MaxSandboxes != 9 {
				t.Errorf("reload did not apply: %d", GetConfig().Sandbox.MaxSandboxes)
			}
		case <-time.After(5 * time.Second):
			t.Fatal("polling watcher did not reload within 5s")
		}
	})

	t.Run("addWatch EMFILE", func(t *testing.T) {
		watcherNewFn = origNew
		watcherAddFn = func(w *fsnotify.Watcher, path string) error {
			return errors.New("inotify_add_watch: EMFILE")
		}

		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()

		reloaded := make(chan struct{}, 1)
		if err := WatchAndReload(ctx, path, func(old, new_ *Config) {
			select {
			case reloaded <- struct{}{}:
			default:
			}
		}); err != nil {
			t.Fatalf("watch: %v", err)
		}

		time.Sleep(100 * time.Millisecond)
		if err := os.WriteFile(path, []byte("sandbox:\n  max_sandboxes: 3\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		select {
		case <-reloaded:
			if GetConfig().Sandbox.MaxSandboxes != 3 {
				t.Errorf("reload did not apply: %d", GetConfig().Sandbox.MaxSandboxes)
			}
		case <-time.After(5 * time.Second):
			t.Fatal("polling watcher did not reload within 5s")
		}
	})
}

func TestWatchAndReloadNonInotifyAddError(t *testing.T) {
	origNew := watcherNewFn
	origAdd := watcherAddFn
	origClose := watcherCloseFn
	t.Cleanup(func() {
		watcherNewFn = origNew
		watcherAddFn = origAdd
		watcherCloseFn = origClose
	})

	stub := &fsnotify.Watcher{
		Events: make(chan fsnotify.Event),
		Errors: make(chan error),
	}
	watcherNewFn = func() (*fsnotify.Watcher, error) { return stub, nil }
	watcherAddFn = func(w *fsnotify.Watcher, path string) error {
		return errors.New("permission denied")
	}
	watcherCloseFn = func(w *fsnotify.Watcher) error { return nil }

	dir := t.TempDir()
	path := filepath.Join(dir, "config.yaml")
	if err := os.WriteFile(path, []byte("sandbox:\n  max_sandboxes: 1\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	ctx := context.Background()
	err := WatchAndReload(ctx, path)
	if err == nil {
		t.Fatal("expected error for non-inotify add failure")
	}
	if isInotifyLimitError(err) {
		t.Fatalf("expected non-inotify error, got: %v", err)
	}
}

func TestAtomicConfigMapReload(t *testing.T) {
	t.Setenv("GRASP_MAX_CONCURRENT_TURNS", "")
	defer StoreConfig(GetConfig())
	dir := t.TempDir()
	path := func(file string) string { return filepath.Join(dir, file) }
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	stamp := time.Unix(1700000000, 0)
	// Both revisions have the same size and timestamp. Polling must detect the
	// new file even when those values do not change.
	for revision, value := range map[string]string{"..old": "1", "..new": "9"} {
		file := path(revision + "/config.yaml")
		must(os.Mkdir(path(revision), 0700))
		data := "sandbox:\n  max_sandboxes: " + value + "\nengine:\n  max_concurrent_turns: " + value + "\n"
		must(os.WriteFile(file, []byte(data), 0600))
		must(os.Chtimes(file, stamp, stamp))
	}
	config := path("config.yaml")
	must(os.Symlink("..old", path("..data")))
	must(os.Symlink("..data/config.yaml", config))
	before, err := os.Stat(config)
	must(err)
	must(Load(config))
	boot := NewBootstrap(t.Context(), GetConfig())
	if got := boot.ConcurrentTurns(); got != 1 {
		t.Fatalf("initial turn limit = %d, want 1", got)
	}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	reloaded := make(chan int, 1)
	must(WatchAndReload(ctx, config, func(old, next *Config) {
		select {
		case reloaded <- next.Sandbox.MaxSandboxes:
		default:
		}
	}))
	must(os.Symlink("..new", path("..data_tmp")))
	must(os.Rename(path("..data_tmp"), path("..data")))
	after, err := os.Stat(config)
	must(err)
	if !snapshotChanged(before, after) || snapshotChanged(after, after) {
		t.Fatal("polling missed the file replacement")
	}
	select {
	case value := <-reloaded:
		if got := boot.ConcurrentTurns(); got != 9 {
			t.Fatalf("turn limit after mounted volume update = %d, want 9", got)
		}
		if value != 9 || boot.Identity().MaxSandboxes != 9 || boot.Sandbox.Sandbox.MaxSandboxes != 1 {
			t.Fatalf("reload: got %d, live %d, startup %d", value, boot.Identity().MaxSandboxes, boot.Sandbox.Sandbox.MaxSandboxes)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("atomic symlink replacement did not reload live settings")
	}
}

func TestConfigEventIgnoresUnrelatedChanges(t *testing.T) {
	dir := t.TempDir()
	config := filepath.Join(dir, "config.yaml")
	data := filepath.Join(dir, "..data")
	if configEvent(config, fsnotify.Event{Name: data, Op: fsnotify.Create}) {
		t.Fatal("a regular file must not react to a projected volume change")
	}
	if err := os.Symlink("..data/config.yaml", config); err != nil {
		t.Fatal(err)
	}
	for _, ev := range []fsnotify.Event{
		{Name: filepath.Join(dir, "..data_tmp"), Op: fsnotify.Create},
		{Name: filepath.Join(dir, "other", "..data"), Op: fsnotify.Rename},
		{Name: config, Op: fsnotify.Chmod},
		{Name: data, Op: fsnotify.Remove},
	} {
		if configEvent(config, ev) {
			t.Errorf("unexpected reload on %v", ev)
		}
	}
}
