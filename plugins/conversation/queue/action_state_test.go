package turnqueue

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"

	turnqueueschema "github.com/cocofhu/grasp/plugins/conversation/queue/schema"
	conversationturn "github.com/cocofhu/grasp/plugins/conversation/records/api/turn"
)

const missingCall = `{"calls":[{"callId":"missing","kind":"send"}]}`

func TestReviewRetirement(t *testing.T) {
	const mixed = `{"calls":[{"callId":"ok","kind":"write","receipt":{"value":"private-ok"}},{"callId":"missing","kind":"send"},{"callId":"rejected","kind":"publish","receipt":{"failure":"private-failure"}},{"callId":"second","kind":"handoff"}]}`
	row := turnqueueschema.ChatExecution{TurnID: "A", ActionState: mixed}
	values, err := retirementValues(row, []PendingTurn{{ID: "B", Payload: []byte("private-input")}, {ID: "C"}})
	if err != nil || values["review_id"] != row.TurnID || values["claim"] != nil || values["turn_id"] != "" || values["expires_at"] != 0 {
		t.Fatalf("incorrect retirement: %v %v", values, err)
	}
	raw := values["action_state"].(string)
	state, err := decodeActions(raw)
	if err != nil || !slices.Equal(state.Waiters, []string{"B", "C"}) || strings.Contains(raw, "private") {
		t.Fatalf("retained results or lost order: %s %v", raw, err)
	}
	view, err := reviewSnapshot(turnqueueschema.ChatExecution{ReviewID: "A", ActionState: raw})
	want := []conversationturn.Action{{CallID: "missing", Kind: conversationturn.ActionSend}, {CallID: "second", Kind: conversationturn.ActionHandoff}}
	if err != nil || view == nil || view.TurnID != "A" || view.Waiting != 2 || !slices.Equal(view.Actions, want) {
		t.Fatalf("wrong unresolved operations: %+v %v", view, err)
	}
	visible, err := json.Marshal(view)
	if err != nil || strings.Contains(string(visible), "waiters") || strings.Contains(string(visible), "receipt") {
		t.Fatalf("unsafe owner projection: %s %v", visible, err)
	}
}

func TestReviewEmptyQueue(t *testing.T) {
	row := turnqueueschema.ChatExecution{TurnID: "A"}
	for _, raw := range []string{"", `{"calls":[{"callId":"known","kind":"send","receipt":{"failure":"original"}}]}`} {
		row.ActionState = raw
		values, err := retirementValues(row, nil)
		if _, held := values["review_id"]; err != nil || held || values["action_state"] != "" {
			t.Fatalf("resolved call retained: %v %v", values, err)
		}
	}
	row.ActionState = missingCall
	values, err := retirementValues(row, nil)
	if err != nil || values["review_id"] != "A" {
		t.Fatal("missing hold on empty FIFO", err)
	}
	raw := values["action_state"].(string)
	view, err := reviewSnapshot(turnqueueschema.ChatExecution{ReviewID: "A", ActionState: raw})
	if err != nil || view == nil || view.Waiting != 0 || len(view.Actions) != 1 || view.Actions[0].CallID != "missing" {
		t.Fatal("lost empty review", view, err)
	}
	if ids, err := reviewDiscard(raw, nil, conversationturn.ReviewCancel); err != nil || len(ids) != 0 {
		t.Fatal("cancel attempted to discard an absent waiter", ids, err)
	}
	if values, err := retirementValues(row, []PendingTurn{{ID: "B", Started: true}}); !errors.Is(err, ErrQueueReplaced) || values != nil {
		t.Fatal("held a started turn", values, err)
	}
}

func TestReviewDecisionRange(t *testing.T) {
	const raw = `{"calls":[{"callId":"missing","kind":"send"}],"waiters":["B","C"]}`
	b, c := turnqueueschema.ChatPendingTurn{ID: "B"}, turnqueueschema.ChatPendingTurn{ID: "C", Position: 1}
	for _, choice := range []conversationturn.ReviewChoice{conversationturn.ReviewContinue, conversationturn.ReviewCancel} {
		ids, err := reviewDiscard(raw, []turnqueueschema.ChatPendingTurn{b, c}, choice)
		var want []string
		if choice == conversationturn.ReviewCancel {
			want = []string{"B", "C"}
		}
		if err != nil || !slices.Equal(ids, want) {
			t.Fatalf("wrong discard set for %s: %v %v", choice, ids, err)
		}
		for _, changed := range [][]turnqueueschema.ChatPendingTurn{
			{b}, {b, c, {ID: "new", Position: 2}}, {{ID: "C"}, {ID: "B", Position: 1}},
			{b, {ID: "C", Position: 2}}, {b, {ID: "C", Position: 1, Started: true}},
		} {
			if ids, err := reviewDiscard(raw, changed, choice); !errors.Is(err, ErrQueueReplaced) || ids != nil {
				t.Fatalf("%s accepted changed rows: %+v", choice, changed)
			}
		}
	}
}

func TestReviewInvalidCheckpoint(t *testing.T) {
	for _, raw := range []string{"{", `{"calls":[]}`, `{"calls":[{}]}`, `{"calls":[{"callId":"ok","kind":"send","receipt":{"ok":true}}]}`} {
		if view, err := reviewSnapshot(turnqueueschema.ChatExecution{ReviewID: "A", ActionState: raw}); err == nil || view != nil {
			t.Fatalf("presented invalid review: %s", raw)
		}
		if ids, err := reviewDiscard(raw, nil, conversationturn.ReviewContinue); err == nil || ids != nil {
			t.Fatalf("released invalid review: %s", raw)
		}
	}
	if values, err := retirementValues(turnqueueschema.ChatExecution{TurnID: "A", ActionState: "{"}, nil); err == nil || values != nil {
		t.Fatal("damaged evidence cleared", values, err)
	}
	store := NewPendingStore(nil)
	if review, err := store.ActionReview(t.Context(), "chat"); review != nil || err != nil {
		t.Fatal("disabled queue exposed an action", review, err)
	}
	if ok, err := store.DecideReview(t.Context(), "chat", "A", conversationturn.ReviewChoice("unknown"), nil); ok || !errors.Is(err, ErrQueueReplaced) {
		t.Fatal("invalid choice released the queue", ok, err)
	}
	if err := store.CheckpointActions(t.Context(), "chat", "A", "claim", []ActionEvidence{{Receipt: json.RawMessage("{")}}); err == nil {
		t.Fatal("stored an invalid receipt")
	}
}

func TestReviewPublicationBarrier(t *testing.T) {
	stream := NewStream(4)
	stream.journal = &journal{}
	const body = `{"rawInput":"private"}`
	attempts := 0
	stream.PrepareAcp(func(_ context.Context, raw json.RawMessage) (json.RawMessage, error) {
		attempts++
		if string(raw) != body {
			t.Fatal("retry changed payload")
		}
		return nil, ErrQueueReplaced
	})
	before := stream.LastSeq()
	for range 2 {
		if stream.PublishAcp(json.RawMessage(body), 1) || stream.LastSeq() != before {
			t.Fatal("a rejected checkpoint advanced the cursor")
		}
	}
	if attempts != 2 || len(stream.turn) != 0 {
		t.Fatalf("lost retry or leaked rejected event: attempts=%d frames=%d", attempts, len(stream.turn))
	}
}
