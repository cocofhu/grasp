package service

import (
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
