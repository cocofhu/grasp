package store_test

import (
	"encoding/json"
	"errors"
	"testing"
	"time"

	"gorm.io/gorm"

	"github.com/cocofhu/grasp/plugins/conversation/records/api"
	messageapi "github.com/cocofhu/grasp/plugins/conversation/records/api/message"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/sessionstate"
	conversationturn "github.com/cocofhu/grasp/plugins/conversation/records/api/turn"
	"github.com/cocofhu/grasp/plugins/conversation/records/internal/store"
	conversationschema "github.com/cocofhu/grasp/plugins/conversation/records/schema"
)

func startCompactMarker(t *testing.T) (*store.Records, api.Session) {
	t.Helper()
	db, records, session := sharedSenderSession(t)
	session.ContextID = "current"
	if err := db.Model(&conversationschema.Conversation{}).Where("id = ?", session.ID).Updates(map[string]any{"status": sessionstate.Running, "context_id": session.ContextID}).Error; err != nil {
		t.Fatal(err)
	}
	input := conversationturn.UserTurn{ID: "cmd", Text: "/compact", Sender: "alice", Admitted: true, Claim: "current"}
	if err := admitProjectInput(t, db, records, session.ID, input); err != nil {
		t.Fatal(err)
	}
	if has, err := records.HasContextHistory(t.Context(), session.ID, session.ContextID); err != nil || has {
		t.Fatal("draft appeared in history", err)
	}
	change := api.ContextChange{Admitted: true, TurnID: input.ID, Claim: input.Claim, Text: input.Text, ContextID: session.ContextID, Pending: messageapi.ContextCommandCompact, Compaction: &conversationturn.Compaction{Mode: conversationturn.CompactNative, State: conversationturn.CompactRunning}}
	for range 2 {
		if err := records.WriteContextChange(t.Context(), session.ID, change, time.Now()); err != nil {
			t.Fatal(err)
		}
	}
	return records, session
}

func TestCompactMarkerClaimAndReceipt(t *testing.T) {
	for _, tc := range []struct {
		state   conversationturn.CompactionState
		want    api.TurnState
		pending bool
	}{
		{conversationturn.CompactUnsupported, api.TurnSucceeded, true},
		{conversationturn.CompactFailed, api.TurnFailed, false},
		{conversationturn.CompactCancelled, api.TurnStopped, false},
		{conversationturn.CompactUnknown, api.TurnFailed, false},
		{conversationturn.CompactCompleted, api.TurnSucceeded, false},
	} {
		t.Run(string(tc.state), func(t *testing.T) {
			records, session := startCompactMarker(t)
			id := session.ID
			out := conversationturn.TurnResult{Claim: "expired", ContextID: session.ContextID, Compaction: &conversationturn.Compaction{Mode: conversationturn.CompactNative, State: tc.state}, Events: []json.RawMessage{json.RawMessage(`{"turnSeq":5}`)}}
			save := func() error { return records.SaveTurnResult(id, "cmd", time.Now(), out, nil) }
			if err := save(); !errors.Is(err, gorm.ErrInvalidData) {
				t.Fatal("expired owner", err)
			}
			out.Claim = "current"
			if err := save(); err != nil {
				t.Fatal(err)
			}
			out.Compaction.State = conversationturn.CompactCancelled
			if err := save(); err != nil {
				t.Fatal(err)
			}
			if states, err := records.SavedTurnStates(t.Context(), id, []string{"cmd"}); err != nil || states["cmd"] != tc.want {
				t.Fatal(states, err)
			}
			if got, err := records.Load(id); err != nil || (got.ContextResetPending == messageapi.ContextCommandCompact) != tc.pending {
				t.Fatal("invalid reset pending", err)
			}
			page, _, err := records.ReadMessagePage(id, session.UserID, "", 10)
			if err != nil || len(page) != 1 || page[0].Sender != "alice" || page[0].Role != messageapi.ConversationMessageRoleSystem {
				t.Fatal("missing shared author", err)
			}
			if reply, events, err := records.FinalReply(t.Context(), id, "cmd"); err != nil || reply != "reply:cmd" || len(events) != 1 {
				t.Fatal("missing receipt", err)
			}
		})
	}
}

func TestCompactLostOwnerNeverCreatesReply(t *testing.T) {
	for _, discard := range []bool{false, true} {
		records, session := startCompactMarker(t)
		if discard {
			if err := records.StopDiscardedInputs(t.Context(), session.ID, []string{"cmd"}); err != nil {
				t.Fatal(err)
			}
		} else if ok, err := records.SettleOwnedTurn(session.ID, "cmd", "current"); err != nil || !ok {
			t.Fatal("unsettled marker", err)
		}
		if states, err := records.SavedTurnStates(t.Context(), session.ID, []string{"cmd"}); err != nil || states["cmd"] != api.TurnFailed {
			t.Fatal(states, err)
		}
		if reply, _, err := records.FinalReply(t.Context(), session.ID, "cmd"); err != nil || reply != "" {
			t.Fatal("fabricated receipt", err)
		}
	}
}

func TestCompactLatePublicationCannotReopenMarker(t *testing.T) {
	records, session := startCompactMarker(t)
	change := api.ContextChange{
		Admitted: true, TurnID: "cmd", Claim: "current", Text: "/compact", ContextID: "previous",
		Pending: messageapi.ContextCommandCompact, Compaction: &conversationturn.Compaction{Mode: conversationturn.CompactNative, State: conversationturn.CompactRunning},
	}
	publish := func() error { return records.WriteContextChange(t.Context(), session.ID, change, time.Now()) }
	if err := publish(); !errors.Is(err, gorm.ErrRecordNotFound) {
		t.Fatal("accepted stale context", err)
	}
	out := conversationturn.TurnResult{Claim: change.Claim, ContextID: session.ContextID, Compaction: &conversationturn.Compaction{Mode: conversationturn.CompactNative, State: conversationturn.CompactCompleted}}
	if err := records.SaveTurnResult(session.ID, change.TurnID, time.Now(), out, nil); err != nil {
		t.Fatal(err)
	}
	change.ContextID = session.ContextID
	if err := publish(); !errors.Is(err, gorm.ErrRecordNotFound) {
		t.Fatal("accepted late publication", err)
	}
	states, err := records.SavedTurnStates(t.Context(), session.ID, []string{change.TurnID})
	if err != nil || states[change.TurnID] != api.TurnSucceeded {
		t.Fatal("lost completed marker", states, err)
	}
}
