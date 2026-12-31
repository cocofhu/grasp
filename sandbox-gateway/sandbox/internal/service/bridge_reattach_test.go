package service

import (
	"context"
	"slices"
	"testing"
	"testing/synctest"
	"time"

	"backend/internal/provider"

	"github.com/cocofhu/grasp/link"
)

func TestReattachKeepsRunningOperation(t *testing.T) {
	// The process-wide thaw watcher must outlive the virtual clock.
	thawCount()
	synctest.Test(t, func(t *testing.T) {
		agent := &lifeAgent{transport: provider.LongLived}
		b, first := lifeBridge(t, agent)
		defer b.shutdown()
		op := Operation{OpID: link.TurnOperation("reattach"), Epoch: 1}
		if err := b.ChatWithLimits("original", op, "chat", nil, 0, 0); err != nil {
			t.Fatal(err)
		}
		if got := awaitPrompt(t, first); got != "original" {
			t.Fatal(got)
		}

		// The worker has no attached client while the Runner re-registers.
		time.Sleep(time.Minute)
		op.Epoch++
		if admitted, err := b.ObservePrompt(op); err != nil || !admitted {
			t.Fatalf("original operation not admitted: %v", err)
		}
		if err := b.ChatWithLimits("duplicate", op, "chat", nil, 0, 0); err != nil {
			t.Fatal(err)
		}
		check := func(phase string) {
			t.Helper()
			synctest.Wait()
			if opens, _ := agent.opened(); len(opens) != 1 || b.Session() != first || first.ctx.Err() != nil {
				t.Fatal("agent session changed during reattachment")
			}
			history := b.UserTimelineForClient()
			if len(history) != 1 || history[0]["opId"] != op.OpID || history[0]["phase"] != phase || history[0]["text"] != "original" {
				t.Fatalf("unexpected recovery snapshot: %v", history)
			}
			select {
			case text := <-first.started:
				t.Fatalf("operation replayed: %q", text)
			default:
			}
		}
		check("running")
		close(first.release)
		check("done")
	})
}

// Keep a real tail queued behind the operation whose transport is being
// refreshed. Observers must never retire a prompt that could have run.
func TestPlatformRefreshKeepsQueuedTail(t *testing.T) {
	thawCount()
	t.Run("recover", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) { checkRefreshQueue(t, 1, []string{"first", "head", "tail"}) })
	})
	t.Run("retire", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) { checkRefreshQueue(t, 2, []string{"first", "tail"}) })
	})
}

func checkRefreshQueue(t *testing.T, failures int, want []string) {
	agent := &lifeAgent{transport: provider.LongLived}
	b, first := lifeBridge(t, agent)
	defer b.shutdown()
	var bindings []string
	b.BeginPlatformTurn = func(_ context.Context, op string, _ bool) (provider.PlatformCall, func()) {
		bindings = append(bindings, op)
		return nil, func() { bindings = append(bindings, "end "+op) }
	}
	for i, text := range []string{"first", "head", "tail"} {
		op := Operation{OpID: link.TurnOperation(text), Epoch: int64(i + 1)}
		if err := b.ChatWithLimits(text, op, "chat", nil, 0, 0); err != nil {
			t.Fatal(err)
		}
	}
	if awaitPrompt(t, first) != "first" {
		t.Fatal("first turn did not run")
	}
	agent.mu.Lock()
	agent.failOpens = failures
	agent.mu.Unlock()
	close(first.release)
	var expected []string
	for i, text := range want {
		op := link.TurnOperation(text)
		expected = append(expected, op, "end "+op)
		if i == 0 {
			continue
		}
		opens, sessions := awaitOpens(t, agent, i+1)
		if opens[i].ResumeSessionID != first.id || awaitPrompt(t, sessions[i]) != text {
			t.Fatalf("lost original session or queued %q", text)
		}
		close(sessions[i].release)
	}
	synctest.Wait()
	if !slices.Equal(bindings, expected) {
		t.Fatalf("unexpected platform bindings %v, want %v", bindings, expected)
	}
	for i, text := range []string{"first", "head", "tail"} {
		op := Operation{OpID: link.TurnOperation(text), Epoch: int64(i + 4)}
		if ok, err := b.ObservePrompt(op); err != nil || ok != slices.Contains(want, text) {
			t.Fatalf("observation of %q: admitted=%v err=%v", text, ok, err)
		}
	}
}
