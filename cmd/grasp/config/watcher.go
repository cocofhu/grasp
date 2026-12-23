package config

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/fsnotify/fsnotify"
	"github.com/rs/zerolog/log"
)

// ReloadCallback is invoked after a successful reload with the old and new
// configs so callers can diff and react.
type ReloadCallback func(old, new_ *Config)

// test hooks for injecting fsnotify failures in unit tests.
var (
	watcherNewFn = func() (*fsnotify.Watcher, error) {
		return fsnotify.NewWatcher()
	}
	watcherAddFn = func(w *fsnotify.Watcher, path string) error {
		return w.Add(path)
	}
	watcherCloseFn = func(w *fsnotify.Watcher) error {
		return w.Close()
	}
)

type reloadScheduler struct {
	path      string
	callbacks []ReloadCallback
	debounce  *time.Timer
}

func (s *reloadScheduler) trigger() {
	if s.debounce != nil {
		s.debounce.Stop()
	}
	s.debounce = time.AfterFunc(1*time.Second, func() {
		old := appConfig.Load()
		newCfg, err := Reload(s.path)
		if err != nil {
			log.Warn().Err(err).Msg("config: reload failed (keeping old config)")
			return
		}
		logReloadDiff(old, newCfg)
		for _, cb := range s.callbacks {
			cb(old, newCfg)
		}
	})
}

func (s *reloadScheduler) stop() {
	if s.debounce != nil {
		s.debounce.Stop()
	}
}

// ConfigMap mounts keep the public symlink in place and atomically
// replace the sibling ..data link. Ignore other mount or directory events.
func configEvent(path string, ev fsnotify.Event) bool {
	if ev.Op&(fsnotify.Write|fsnotify.Create|fsnotify.Rename) == 0 {
		return false
	}
	name := filepath.Clean(ev.Name)
	if name == filepath.Clean(path) {
		return true
	}
	if name != filepath.Join(filepath.Dir(path), "..data") {
		return false
	}
	target, err := os.Readlink(path)
	return err == nil && filepath.Dir(target) == "..data"
}

func snapshotChanged(before, after os.FileInfo) bool {
	return before == nil || !os.SameFile(before, after) ||
		!before.ModTime().Equal(after.ModTime()) || before.Size() != after.Size()
}

func isInotifyLimitError(err error) bool {
	if err == nil {
		return false
	}
	msg := strings.ToLower(err.Error())
	return strings.Contains(msg, "inotify") ||
		strings.Contains(msg, "emfile") ||
		strings.Contains(msg, "too many open files")
}

// WatchAndReload monitors the config file for changes (e.g. ConfigMap volume
// updates) and reloads on WRITE/CREATE/RENAME events, debounced by 1s to
// avoid partial reads mid-write.
//
// It watches the directory (not the file) because ConfigMap updates
// rename-and-replace the file, which drops an inode-level watch. Cancel ctx to
// stop the watcher. callbacks run sequentially after each successful reload.
//
// When fsnotify fails due to inotify instance limits (EMFILE), it falls back
// to polling the file every 1s (identity, mtime, size). Non-inotify errors (missing path,
// permission denied) still return an error.
//
// K8s preview manual verification (no CI E2E required):
//   - EMFILE / inotify exhausted: expect warn (fsnotify failure) then info with
//     mode=polling, interval=1s; update ConfigMap and confirm GetConfig() changes ~1–2s.
//   - fsnotify healthy: info without mode=polling; ConfigMap update still hot-reloads.
func WatchAndReload(ctx context.Context, path string, callbacks ...ReloadCallback) error {
	// Read the hooks once: the watcher goroutine outlives this call and must
	// not read the package-level vars again (tests swap them).
	closeWatcher := watcherCloseFn
	watcher, err := watcherNewFn()
	if err != nil {
		if isInotifyLimitError(err) {
			startPollingReload(ctx, path, callbacks, err)
			return nil
		}
		return err
	}

	dir := filepath.Dir(path)
	if err := watcherAddFn(watcher, dir); err != nil {
		_ = closeWatcher(watcher)
		if isInotifyLimitError(err) {
			startPollingReload(ctx, path, callbacks, err)
			return nil
		}
		return err
	}

	go func() {
		defer func() { _ = closeWatcher(watcher) }()
		scheduler := &reloadScheduler{path: path, callbacks: callbacks}
		defer scheduler.stop()
		for {
			select {
			case <-ctx.Done():
				return

			case ev, ok := <-watcher.Events:
				if !ok {
					return
				}
				if configEvent(path, ev) {
					scheduler.trigger()
				}

			case err, ok := <-watcher.Errors:
				if !ok {
					return
				}
				log.Warn().Err(err).Msg("config: watcher error")
			}
		}
	}()

	log.Info().Str("path", path).Msg("config: watching for changes (hot-reload enabled)")
	return nil
}

func startPollingReload(ctx context.Context, path string, callbacks []ReloadCallback, reason error) {
	log.Warn().Err(reason).Msg("config: fsnotify unavailable, falling back to polling")
	log.Info().
		Str("path", path).
		Str("mode", "polling").
		Str("interval", "1s").
		Msg("config: watching for changes (hot-reload enabled)")

	snapshot, err := os.Stat(path)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		log.Warn().Err(err).Str("path", path).Msg("config: polling initial stat failed")
	}

	go func() {
		scheduler := &reloadScheduler{path: path, callbacks: callbacks}
		defer scheduler.stop()

		ticker := time.NewTicker(1 * time.Second)
		defer ticker.Stop()

		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				current, err := os.Stat(path)
				if err != nil {
					continue
				}
				if snapshotChanged(snapshot, current) {
					snapshot = current
					scheduler.trigger()
				}
			}
		}
	}()
}

func logReloadDiff(old, new_ *Config) {
	if old == nil {
		log.Info().Msg("config: reload (initial)")
		return
	}
	log.Info().Msg("config: reloaded successfully")
	if old.Server.Port != new_.Server.Port {
		log.Warn().Int("old", old.Server.Port).Int("new", new_.Server.Port).
			Msg("config: server.port changed — requires restart to take effect")
	}
	if old.Database.Path != new_.Database.Path {
		log.Warn().Str("old", old.Database.Path).Str("new", new_.Database.Path).
			Msg("config: database.path changed — requires restart to take effect")
	}
	if old.SecretsKey() != new_.SecretsKey() {
		log.Warn().Msg("config: use offline rotate-secrets before changing the credential key")
	}
	if old.Database != new_.Database || old.Engine.MaxConcurrentTurns != new_.Engine.MaxConcurrentTurns {
		log.Warn().Msg("config: database driver or connection settings changed — requires restart to take effect")
	}
}
