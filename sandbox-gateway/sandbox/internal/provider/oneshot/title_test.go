package oneshot

import (
	"encoding/json"
	"testing"
)

func TestNativeTitleCannotBindOrRenameAnotherSession(t *testing.T) {
	var frames []json.RawMessage
	e := &engine{onEvent: func(raw json.RawMessage) { frames = append(frames, raw) }}
	a := &turnAccumulator{e: e}
	a.apply(ParseResult{SessionID: "foreign", SessionTitle: "Ignore"})
	if a.newSID != "" || e.sessionID != "" {
		t.Fatal("title bound the session")
	}
	a.newSID = "root"
	a.apply(ParseResult{SessionID: "foreign", SessionTitle: "Ignore"})
	a.apply(ParseResult{SessionTitle: "Ignore"})
	a.apply(ParseResult{SessionID: "root", SessionTitle: "Root title"})
	var event struct {
		SessionID string
		Update    struct{ SessionUpdate, Title string }
	}
	if len(frames) != 1 || json.Unmarshal(frames[0], &event) != nil || event.SessionID != "root" || event.Update.SessionUpdate != "session_info_update" || event.Update.Title != "Root title" {
		t.Fatalf("frames: %s", frames)
	}
}

func TestEarlyTitleWaitsForMatchingSession(t *testing.T) {
	var frames []json.RawMessage
	e := &engine{onEvent: func(raw json.RawMessage) { frames = append(frames, raw) }}
	a := newTurnAccumulator(e, &backgroundShells{}, nil)
	for _, id := range []string{"", "child", "root", "root", "other"} {
		a.apply(ParseResult{SessionID: id, SessionTitle: "Title for " + id})
	}
	if a.newSID != "" || e.sessionID != "" || len(frames) != 0 {
		t.Fatal("early title was published or bound")
	}
	a.apply(ParseResult{SessionID: "root"})
	a.apply(ParseResult{SessionID: "root"})
	var event struct {
		SessionID string
		Update    struct{ Title string }
	}
	if a.earlyTitles != nil || len(frames) != 1 || json.Unmarshal(frames[0], &event) != nil || event.SessionID != "root" || event.Update.Title != "Title for root" {
		t.Fatalf("early title frames: %s", frames)
	}
}
