package session

import (
	"encoding/json"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/cocofhu/grasp/internal/plugintest"
	turnqueue "github.com/cocofhu/grasp/plugins/conversation/queue"
	messageapi "github.com/cocofhu/grasp/plugins/conversation/records/api/message"
	conversationturn "github.com/cocofhu/grasp/plugins/conversation/records/api/turn"
	"github.com/cocofhu/grasp/plugins/sandbox/gateway"
)

// Wait for the exact published calls, not a controller-local counter. This
// also checks what a subscriber can see before a lease transfer.
func (r *actionRun) awaitDelivery(t *testing.T) {
	t.Helper()
	live, stop, err := r.owner.Subscribe(r.key, "alice", -1, "")
	if err != nil {
		t.Fatal(err)
	}
	defer stop()
	r.a = actionEnqueue(t, r.owner, r.key, "A")
	want := []string{fixtureCall}
	if len(r.fixture.order) > 0 {
		want = nil
		for _, id := range r.fixture.order {
			want = append(want, id)
			if id == receiptedCall {
				want = append(want, id)
			}
		}
	}
	timeout := time.After(8 * time.Second)
	var got []string
	for len(got) < len(want) {
		select {
		case ev, ok := <-live:
			if !ok {
				t.Fatal("subscriber disconnected before dispatch")
			}
			if ev.Type != turnqueue.FrameAcp {
				continue
			}
			c, _ := gateway.ActionFrame(ev.Data, gateway.TurnOperation(r.a))
			if !r.fixture.readOnly && (strings.Contains(string(ev.Data), "private-argument") || strings.Contains(string(ev.Data), "sensitive-title")) {
				t.Fatal("sensitive arguments published")
			}
			got = append(got, c.CallID)
		case <-timeout:
			t.Fatalf("published %v want %v", got, want)
		}
	}
	if !slices.Equal(got, want) {
		t.Fatalf("published %v want %v", got, want)
	}
}

func (r *actionRun) checkWakeups(t *testing.T) {
	t.Helper()
	if !plugintest.Selected("redis") || os.Getenv("TEST_REDIS_ADDR") == "" {
		return
	}
	ch, stop := r.peer.runtime.PendingStore().Watch(r.key)
	defer stop()
	waitFor(t, "Redis notification from original replica", func() bool {
		r.owner.runtime.PendingStore().Notify(r.key)
		select {
		case <-ch:
			return true
		default:
			return false
		}
	})
	t.Log("confirmed Redis notification between replicas")
}

func TestExternalActionMixedReceiptsPostgres(t *testing.T) {
	for _, order := range [][]string{{receiptedCall, fixtureCall}, {fixtureCall, receiptedCall}} {
		t.Run(order[0]+"-first", func(t *testing.T) {
			f := newActionFixture(t, messageapi.ToolCallStatusUnset, false, order...)
			r := runActionFixture(t, f)
			r.checkWakeups(t)
			peer := actionPeer(t, r.owner, r.cfg)
			r.refresh(t, r.peer)
			r.refresh(t, peer)
			rows, err := peer.Messages(r.key, "alice")
			if err != nil || len(rows) != 2 || rows[1].TurnID != r.a || rows[1].Status != messageapi.ConversationMessageStatusFailed {
				t.Fatal("wrong transcript", len(rows), err)
			}
			events, err := json.Marshal(rows[1].Events)
			if err != nil || strings.Count(string(events), "sent-827") != 1 || strings.Count(string(events), fixtureReceiptBody()) != 1 || strings.Contains(string(events), "private-argument") {
				t.Fatal("missing, duplicate or unsafe receipt", err)
			}
			if ok, err := peer.DecideActionReview(t.Context(), r.key, "alice", r.a, conversationturn.ReviewContinue); err != nil || !ok {
				t.Fatal("continue", ok, err)
			}
			waitFor(t, "released queue", func() bool {
				remaining, err := peer.runtime.PendingStore().ReadQueue(t.Context(), r.key, false)
				return err == nil && len(remaining) == 0 && len(f.operations()) >= 3
			})
			r.assertOperations(t, r.a, r.b, r.c)
			if f.receiptedPosts.Load() != 1 {
				t.Fatal("receipted action repeated")
			}
			t.Logf("order=%v POST=1 per call lookup=%s only, one saved receipt, starts=A/B/C", order, fixtureCall)
		})
	}
}
