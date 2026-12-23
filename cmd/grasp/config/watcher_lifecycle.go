package config

import (
	"context"
	"sync"
)

// Watcher owns reload notifications for the running server.
type Watcher struct {
	mu     sync.Mutex
	cancel context.CancelFunc
}

// Start watches the same configuration file used at startup.
func (w *Watcher) Start(parent context.Context, path string) error {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.cancel != nil {
		return nil
	}
	ctx, cancel := context.WithCancel(parent)
	if err := WatchAndReload(ctx, path); err != nil {
		cancel()
		return err
	}
	w.cancel = cancel
	return nil
}

// Stop releases the watcher and cancels pending reloads.
func (w *Watcher) Stop() {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.cancel != nil {
		w.cancel()
		w.cancel = nil
	}
}
