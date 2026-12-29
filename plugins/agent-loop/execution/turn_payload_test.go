package conversationops

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	turnqueue "github.com/cocofhu/grasp/plugins/conversation/queue"
)

func TestRecordedInputSurvivesRepeatedRecovery(t *testing.T) {
	rt := &Runtime[struct{}]{ports: RuntimePorts[struct{}]{
		ResumeStart: func(string, string) (time.Time, error) { return time.Now(), nil },
	}}
	for _, id := range []string{"", "prior-context"} {
		rows := []turnqueue.PendingTurn{{
			ID: "first", Started: true,
			Payload: []byte(`{"ID":"first","Claim":"old","Text":"review","HandoffContextID":"` + id + `"}`),
		}}
		for range 2 {
			snapshot, err := decodeSavedQueue(rows)
			if err != nil {
				t.Fatal(err)
			}
			turns, err := rt.interruptedTurns("chat", snapshot, true)
			if err != nil || len(turns) != 1 {
				t.Fatalf("recovered %d inputs: %v", len(turns), err)
			}
			q := turns[0]
			if saved, ok := q.RecordedInput(); !ok || saved.ID != "first" || saved.ContextID != id ||
				q.dispatched(true) || q.joinsRunningTurn() || validateTurnOrder([]*Turn{{ID: "later"}, q}) == nil {
				t.Fatalf("lost or reordered recorded input: %+v", q)
			}
			rows[0].Payload, err = json.Marshal(q)
			if err != nil {
				t.Fatal(err)
			}
			sent, err := json.Marshal(q.Dispatched())
			if err != nil || bytes.Contains(sent, []byte("HandoffContextID")) {
				t.Fatalf("dispatch kept preparation state: %s, %v", sent, err)
			}
		}
	}
}

func TestForwardedAdmissionRejectsRetiredFields(t *testing.T) {
	validated := 0
	hooks := QueueHooks{
		CheckForwardedHandoff: func(h *HandoffAdmission) error {
			validated++
			if h.Route != "bound" {
				t.Fatal("lost route")
			}
			return nil
		},
		CheckAdmission: func(context.Context, AdmissionBinding, *Turn) error { return nil },
	}
	for _, tc := range []struct {
		turn, header string
		want         error
	}{
		{header: `,"Artifacts":[{"ID":"file","Revision":1}]`, want: turnqueue.ErrPlatformAccess},
		{turn: `,"HandoffContextID":""`, want: turnqueue.ErrQueueReplaced},
		{header: `,"Artifacts":null`},
		{header: `,"Artifacts":[]`},
		{},
	} {
		body := `{"Turn":{"ID":"turn","Claim":"claim"` + tc.turn + `},"Binding":{"Handoff":{"Route":"bound"` + tc.header + `}}}`
		_, _, err := hooks.decodeAdmission([]byte(body))
		if !errors.Is(err, tc.want) {
			t.Fatalf("decode %s: %v", body, err)
		}
	}
	if validated != 3 {
		t.Fatalf("expected only three valid requests at authorization, got %d", validated)
	}
}
