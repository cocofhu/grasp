package projectchat

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"
)

func TestBindingChangesAreLocalToOneChat(t *testing.T) {
	m, err := New(t.TempDir(), "fixture", 2)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	finish, err := m.beginChange(ctx, "a")
	if err != nil {
		t.Fatal(err)
	}
	releaseA := sync.OnceFunc(finish)
	defer releaseA()
	// A must not hold a mutex needed by B. Both workers are still starting.
	endB, err := m.beginChange(ctx, "b")
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := m.detach("a", true); !ok {
		t.Fatal("cannot reserve a")
	}
	if _, ok := m.detach("b", true); !ok {
		t.Fatal("cannot reserve b")
	}
	if _, ok := m.detach("c", true); ok {
		t.Fatal("oversubscribed the project")
	}
	m.finishSlot("b", nil)
	endB()
	if busy, why := m.RuntimeActivity(); !busy || why != "binding" {
		t.Fatal("lost A's activity after B completed")
	}
	// The second mutation on A must not overlap the first.
	short, stop := context.WithTimeout(ctx, 50*time.Millisecond)
	defer stop()
	if done, err := m.beginChange(short, "a"); !errors.Is(err, context.DeadlineExceeded) {
		if done != nil {
			done()
		}
		t.Fatalf("same chat changed twice: %v", err)
	}
	m.finishSlot("a", nil)
	releaseA()
	next, err := m.beginChange(ctx, "a")
	if err != nil {
		t.Fatal(err)
	}
	next()
	m.Close()
	if done, err := m.beginChange(ctx, "b"); err == nil {
		done()
		t.Fatal("binding after shutdown")
	}
}

func TestConcurrentChatCapacity(t *testing.T) {
	m, err := New(t.TempDir(), "fixture", 1)
	if err != nil {
		t.Fatal(err)
	}
	held, err := m.beginChange(t.Context(), "a")
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := m.detach("a", true); !ok {
		t.Fatal("first slot unavailable")
	}
	live := &worker{done: make(chan struct{})}
	m.finishSlot("a", live)
	held()
	old, ok := m.detach("a", true)
	if !ok || old != live {
		t.Fatal("replacement lost its slot")
	}
	if _, ok := m.detach("b", true); ok {
		t.Fatal("replacement double counted capacity")
	}
	m.finishSlot("a", live)
	close(live.done)
	if _, ok := m.detach("b", true); !ok {
		t.Fatal("exited worker held a slot")
	}
	m.finishSlot("b", nil)
	m.Close()
}
