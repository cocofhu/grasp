package session

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
)

func TestRecheckMembershipBeforeEachDispatch(t *testing.T) {
	for _, at := range []int32{1, 2} {
		t.Run(map[int32]string{1: "before_wake", 2: "before_prompt"}[at], func(t *testing.T) {
			chat := newGateChat(false)
			s, id := startSteerConversation(t, chat)
			var checks atomic.Int32
			WithMembershipCheck(func(ctx context.Context, user string) error {
				if user != "alice" {
					t.Errorf("checked %q", user)
				}
				if checks.Add(1) >= at {
					return errors.New("membership revoked")
				}
				return nil
			})(s)
			if _, err := s.SendWithReferences(id, "alice", "blocked", nil, nil); err != nil {
				t.Fatal(err)
			}
			waitFor(t, "denied turn settled", func() bool { return checks.Load() >= at && s.findQueue(id).Idle() })
			if chat.count() != 0 {
				t.Fatalf("sent %d prompts after revocation", chat.count())
			}
		})
	}
}
