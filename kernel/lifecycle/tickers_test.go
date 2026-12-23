package lifecycle

import (
	"sync"
	"testing"
	"time"
)

func TestTickersScope(t *testing.T) {
	var group Tickers
	removed := group.NewTicker(time.Hour)
	removed.Stop()
	removed.Stop()
	open := group.NewTicker(time.Hour)
	group.Start()
	if open.C == nil || len(group.scope.active) != 1 {
		t.Fatal("start must preserve the existing scope and release individual timers")
	}
	group.Stop()
	group.Stop()
	select {
	case <-open.Done():
	default:
		t.Fatal("stop must release waiters")
	}
	if len(group.scope.active) != 0 {
		t.Fatal("stop left native timers registered")
	}
	late := group.NewTicker(time.Hour)
	if late.C != nil {
		t.Fatal("new timer registered in a stopped scope")
	}
	select {
	case <-late.Done():
	default:
		t.Fatal("a late caller must observe the stop")
	}

	group.Start()
	fresh := group.NewTicker(time.Hour)
	defer group.Stop()
	open.Stop()
	if fresh.Done() == open.Done() || fresh.C == nil || len(group.scope.active) != 1 {
		t.Fatal("restarting must create a fresh scope")
	}
}

func TestTickersConcurrentStop(t *testing.T) {
	var group Tickers
	group.Start()
	var workers sync.WaitGroup
	for range 20 {
		workers.Go(func() {
			ticker := group.NewTicker(time.Hour)
			defer ticker.Stop()
			<-ticker.Done()
		})
	}
	group.Stop()
	workers.Wait()
	if len(group.scope.active) != 0 {
		t.Fatal("a concurrent stop retained a timer")
	}
}
