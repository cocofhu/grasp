// Package scope binds work to a context and joins it before the owner exits.
package scope

import (
	"context"
	"sync"
)

// Scope rejects new work after cancellation. All children receive the same
// cancellation signal and must observe it before their resources are released.
type Scope struct {
	ctx    context.Context
	cancel context.CancelFunc
	mu     sync.Mutex
	active int
	closed bool
	done   chan struct{}
}

func New(parent context.Context) *Scope {
	ctx, cancel := context.WithCancel(parent)
	s := &Scope{ctx: ctx, cancel: cancel, done: make(chan struct{})}
	context.AfterFunc(ctx, s.Cancel)
	return s
}

func (s *Scope) Context() context.Context { return s.ctx }

// Go admits work under the same lock as cancellation, so the scope cannot
// report completion while an accepted goroutine has yet to start.
func (s *Scope) Go(run func(context.Context)) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed || s.ctx.Err() != nil {
		return false
	}
	s.active++
	go func() {
		defer s.finished()
		run(s.ctx)
	}()
	return true
}

func (s *Scope) finished() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.active--
	if s.closed && s.active == 0 {
		close(s.done)
	}
}

// Cancel stops admission and signals all children. A child can call it.
func (s *Scope) Cancel() {
	s.cancel()
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return
	}
	s.closed = true
	if s.active == 0 {
		close(s.done)
	}
}

// Close waits for admitted work. A caller whose deadline elapsed can retry.
func (s *Scope) Close(ctx context.Context) error {
	s.Cancel()
	select {
	case <-s.done:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}
