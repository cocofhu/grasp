package lifecycle

import (
	"context"
	"sync"

	"github.com/cocofhu/grasp/kernel/scope"
)

// Loop owns one background activity. A cancellation request does not free its
// slot while the previous activity is still handling its last operation.
type Loop struct {
	mu     sync.Mutex
	active *scope.Scope
}

func (l *Loop) Start(parent context.Context, run func(context.Context)) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.active != nil {
		return
	}
	active := scope.New(parent)
	if active.Go(func(ctx context.Context) {
		defer func() {
			active.Cancel()
			l.mu.Lock()
			l.active = nil
			l.mu.Unlock()
		}()
		run(ctx)
	}) {
		l.active = active
	}
}

func (l *Loop) current() *scope.Scope {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.active
}

// Stop requests cancellation without waiting for the current operation.
func (l *Loop) Stop() {
	if active := l.current(); active != nil {
		active.Cancel()
	}
}

// Close cancels work and waits for it to leave the resources it uses.
func (l *Loop) Close(ctx context.Context) error {
	if active := l.current(); active != nil {
		return active.Close(ctx)
	}
	return nil
}
