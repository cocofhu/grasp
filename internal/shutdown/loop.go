package shutdown

import (
	"context"
	"sync"
)

// Loop owns a background task whose shutdown boundary is cancellation.
type Loop struct {
	mu     sync.Mutex
	cancel context.CancelFunc
}

// Start runs a single instance of the task within the component's context.
func (l *Loop) Start(parent context.Context, run func(context.Context)) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.cancel != nil {
		return
	}
	ctx, cancel := context.WithCancel(parent)
	l.cancel = cancel
	go func() {
		defer func() {
			cancel()
			l.mu.Lock()
			l.cancel = nil
			l.mu.Unlock()
		}()
		run(ctx)
	}()
}

// Stop requests cancellation without waiting for the current operation.
func (l *Loop) Stop() {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.cancel != nil {
		l.cancel()
	}
}
