package session

import (
	"errors"
	"net/http"
	"slices"
	"testing"
	"time"

	apperr "github.com/cocofhu/grasp/kernel/errors"
	turnqueue "github.com/cocofhu/grasp/plugins/conversation/queue"
	"github.com/cocofhu/grasp/plugins/sandbox/gateway"
)

func TestPeerEditsUseCurrentWorker(t *testing.T) {
	for _, watch := range []bool{false, true} {
		name := "cold"
		if watch {
			name = "subscribed"
		}
		t.Run(name, func(t *testing.T) {
			chat := &steerChat{gateChat: newGateChat(true), status: gateway.SteerDelivered}
			owner, id := startSteerConversation(t, chat)
			defer chat.release()
			peer, _ := newSiblingController(t, owner)
			two := queueBehindRunningTurn(t, owner, id, chat.gateChat)
			if watch {
				_, stop, err := peer.Subscribe(id, "alice", -1, "")
				if err != nil {
					t.Fatal(err)
				}
				defer stop()
			}
			if _, err := owner.SendWithReferences(id, "alice", "withdraw", nil, nil); err != nil {
				t.Fatal(err)
			}
			third := owner.findQueue(id).View().Pending[1].ID
			if err := peer.RemoveQueued(id, "alice", third); err != nil {
				t.Fatal(err)
			}
			if err := peer.RemoveQueued(id, "alice", third); !isEditStatus(err, http.StatusNotFound) {
				t.Fatalf("removed twice: %v", err)
			}
			if out, err := peer.SteerQueued(t.Context(), id, "alice", two); err != nil || out != turnqueue.SteerOutcomeJoined {
				t.Fatalf("steer %v: %v", out, err)
			}
			waitFor(t, "drained", owner.findQueue(id).Idle)
			if !slices.Equal(chat.steered(), []string{"two"}) || len(chat.snapshot()) != 1 {
				t.Fatalf("calls %v, steers %v", chat.snapshot(), chat.steered())
			}
		})
	}
}

func isEditStatus(err error, status int) bool {
	var e *apperr.Error
	return errors.As(err, &e) && e.Status == status
}

func TestTwoPeersCannotWithdrawTwice(t *testing.T) {
	gate := newGateChat(true)
	owner, id := startSteerConversation(t, gate)
	defer gate.release()
	a, _ := newSiblingController(t, owner)
	b, _ := newSiblingController(t, owner)
	target := queueBehindRunningTurn(t, owner, id, gate)
	results := make(chan error, 2)
	for _, peer := range []*Service{a, b} {
		go func() { results <- peer.RemoveQueued(id, "alice", target) }()
	}
	var successes int
	for range 2 {
		select {
		case err := <-results:
			if err == nil {
				successes++
			} else if !isEditStatus(err, http.StatusConflict) && !isEditStatus(err, http.StatusNotFound) {
				t.Fatal(err)
			}
		case <-time.After(5 * time.Second):
			t.Fatal("withdrawal blocked")
		}
	}
	gate.release()
	waitFor(t, "drained", owner.findQueue(id).Idle)
	if successes != 1 || len(gate.snapshot()) != 1 {
		t.Fatalf("withdrawals=%d calls=%v", successes, gate.snapshot())
	}
}
