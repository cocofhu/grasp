package projectchat

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"sync"
	"testing"
	"time"
)

func TestBindingChangesAreLocalToOneChat(t *testing.T) {
	m, err := New(t.TempDir(), "fixture")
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

func TestProjectBindingsExceedStandaloneChatLimit(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("SANDBOX_MAX_CHATS", "1")
	m, err := New(t.TempDir(), "fixture")
	if err != nil {
		t.Fatal(err)
	}
	defer m.Close()
	// Keep real worker processes alive on the supervisor pipe without starting a CLI.
	m.executable = filepath.Join(t.TempDir(), "worker")
	if err := os.WriteFile(m.executable, []byte("#!/bin/sh\nread -r line <&4\n"), 0700); err != nil {
		t.Fatal(err)
	}
	body, err := json.Marshal(launchConfig{CWD: m.workspace, Env: map[string]string{"AGENT_PROVIDER": "opencode"}})
	if err != nil {
		t.Fatal(err)
	}
	bind := func(id string) (*worker, error) {
		finish, err := m.beginChange(t.Context(), id)
		if err != nil {
			return nil, err
		}
		defer finish()
		return m.bind(t.Context(), id, body)
	}
	var workers [9]*worker
	var group sync.WaitGroup
	for i := range workers {
		group.Go(func() {
			w, err := bind(strconv.Itoa(i))
			if err != nil {
				t.Errorf("bind chat %d: %v", i, err)
			}
			workers[i] = w
		})
	}
	group.Wait()
	seen := make(map[*worker]bool)
	for i, w := range workers {
		id := strconv.Itoa(i)
		if w == nil || w.exited() || m.lookup(id) != w {
			t.Fatalf("chat %s lost its worker", id)
		}
		if seen[w] {
			t.Fatalf("chat %s reused another chat's worker", id)
		}
		seen[w] = true
		if again, err := bind(id); err != nil || again != w {
			t.Fatalf("chat %s did not reuse its worker: %v", id, err)
		}
	}
}
