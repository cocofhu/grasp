package lifecycle

import (
	"sync"
	"time"
)

// Tickers owns the periodic work started on demand by one component.
// A zero value can serve callers that use the component outside the server.
type Tickers struct {
	mu    sync.Mutex
	scope *tickerScope
}

type tickerScope struct {
	done    chan struct{}
	active  map[*time.Ticker]struct{}
	stopped bool
}

func newTickerScope() *tickerScope {
	return &tickerScope{
		done:   make(chan struct{}),
		active: make(map[*time.Ticker]struct{}),
	}
}

// Start opens a scope for new timers.
func (t *Tickers) Start() {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.scope == nil || t.scope.stopped {
		t.scope = newTickerScope()
	}
}

// Stop releases all timers in the current scope and wakes their owners.
func (t *Tickers) Stop() {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.scope == nil {
		t.scope = newTickerScope()
	}
	if t.scope.stopped {
		return
	}
	t.scope.stopped = true
	for timer := range t.scope.active {
		timer.Stop()
	}
	clear(t.scope.active)
	close(t.scope.done)
}

// Ticker keeps the native tick channel and its component's shutdown signal.
type Ticker struct {
	C     <-chan time.Time
	owner *Tickers
	scope *tickerScope
	timer *time.Ticker
}

// NewTicker starts a periodic timer relative to this call.
func (t *Tickers) NewTicker(period time.Duration) *Ticker {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.scope == nil {
		t.scope = newTickerScope()
	}
	ticker := &Ticker{owner: t, scope: t.scope}
	if !t.scope.stopped {
		ticker.timer = time.NewTicker(period)
		ticker.C = ticker.timer.C
		t.scope.active[ticker.timer] = struct{}{}
	}
	return ticker
}

// Done closes when the component stops the scope that owns the timer.
func (t *Ticker) Done() <-chan struct{} { return t.scope.done }

// Stop releases this timer when its caller finishes.
func (t *Ticker) Stop() {
	t.owner.mu.Lock()
	defer t.owner.mu.Unlock()
	if _, active := t.scope.active[t.timer]; active {
		t.timer.Stop()
		delete(t.scope.active, t.timer)
	}
}
