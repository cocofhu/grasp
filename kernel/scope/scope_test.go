package scope

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
)

func TestCancellationWaitsForAcceptedWork(t *testing.T) {
	parent, cancel := context.WithCancel(t.Context())
	defer cancel()
	s := New(parent)
	done := make(chan struct{})
	release := make(chan struct{})
	if !s.Go(func(ctx context.Context) {
		<-ctx.Done()
		if !errors.Is(ctx.Err(), context.Canceled) {
			t.Errorf("child context error = %v", ctx.Err())
		}
		close(done)
		<-release
	}) {
		t.Fatal("work refused")
	}
	cancel()
	<-done
	blocked, abort := context.WithCancel(t.Context())
	abort()
	if !errors.Is(s.Close(blocked), context.Canceled) {
		t.Fatal("closed while work was still running")
	}
	if s.Go(func(context.Context) {}) {
		t.Fatal("admitted work during shutdown")
	}
	close(release)
	if err := s.Close(t.Context()); err != nil {
		t.Fatal(err)
	}
}

func TestAdmissionRacesWithClose(t *testing.T) {
	s := New(t.Context())
	var entered, finished atomic.Int32
	var wg sync.WaitGroup
	for range 64 {
		wg.Go(func() {
			if s.Go(func(ctx context.Context) { <-ctx.Done(); finished.Add(1) }) {
				entered.Add(1)
			}
		})
	}
	if err := s.Close(t.Context()); err != nil {
		t.Fatal(err)
	}
	wg.Wait()
	if finished.Load() != entered.Load() {
		t.Fatalf("accepted %d, finished %d", entered.Load(), finished.Load())
	}
}
