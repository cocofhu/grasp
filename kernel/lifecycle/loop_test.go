package lifecycle

import (
	"context"
	"testing"
	"time"
)

func TestLoopCancelsItsOnlyTask(t *testing.T) {
	var loop Loop
	if err := loop.Close(t.Context()); err != nil {
		t.Fatal(err)
	}
	started, stopped := make(chan struct{}), make(chan struct{})
	parent, stop := context.WithCancel(t.Context())
	defer stop()
	loop.Start(parent, func(ctx context.Context) {
		close(started)
		<-ctx.Done()
		close(stopped)
	})
	select {
	case <-started:
	case <-time.After(5 * time.Second):
		t.Fatal("the background task did not start")
	}
	duplicate := make(chan struct{})
	loop.Start(t.Context(), func(context.Context) { close(duplicate) })
	stop()
	select {
	case <-stopped:
	case <-duplicate:
		t.Fatal("a second call started another task")
	case <-time.After(5 * time.Second):
		t.Fatal("the background task did not observe cancellation")
	}
}

func TestCloseJoinsLastOperationAndPreventsOverlap(t *testing.T) {
	var loop Loop
	started, finishing, allowExit := make(chan struct{}), make(chan struct{}), make(chan struct{})
	parent, stop := context.WithCancel(t.Context())
	defer stop()
	loop.Start(parent, func(ctx context.Context) {
		close(started)
		<-ctx.Done()
		close(finishing)
		<-allowExit
	})
	<-started
	stop()
	<-finishing
	loop.Start(t.Context(), func(context.Context) { t.Error("second owner during drain") })
	blocked, cancel := context.WithCancel(t.Context())
	cancel()
	if err := loop.Close(blocked); err != context.Canceled {
		t.Fatalf("close before join = %v", err)
	}
	close(allowExit)
	if err := loop.Close(t.Context()); err != nil {
		t.Fatal(err)
	}
	if err := loop.Close(t.Context()); err != nil {
		t.Fatal(err)
	}
}
