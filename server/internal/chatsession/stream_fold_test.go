package chatsession

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
)

// testFolder folds frames shaped {"run":R,"text":T}.
type testFolder struct{}

func (testFolder) Split(raw json.RawMessage) (string, string, bool) {
	var f struct {
		Run  string  `json:"run"`
		Text *string `json:"text"`
	}
	if json.Unmarshal(raw, &f) != nil || f.Run == "" || f.Text == nil {
		return "", "", false
	}
	return f.Run, *f.Text, true
}

func (testFolder) Join(run, text string) json.RawMessage {
	b, _ := json.Marshal(map[string]string{"run": run, "text": text})
	return b
}

func textFrame(run, text string) json.RawMessage {
	return testFolder{}.Join(run, text)
}

// replayText folds a subscriber's replay the way a viewer applies it.
func replayText(t *testing.T, s *Stream, afterSeq int) (string, []Event) {
	t.Helper()
	ch, unsub := s.Subscribe(func() (map[string]any, bool) { return map[string]any{}, true }, afterSeq)
	defer unsub()
	head := drain(t, ch, 1)[0]
	var got []Event
	for len(ch) > 0 {
		got = append(got, <-ch)
	}
	var b strings.Builder
	for _, ev := range got {
		if ev.Type != FrameAcp {
			fmt.Fprintf(&b, "<%s>", ev.Event)
			continue
		}
		if run, text, ok := (testFolder{}).Split(ev.Data); ok {
			fmt.Fprintf(&b, "[%s:%s]", run, text)
		} else {
			fmt.Fprintf(&b, "{%s}", ev.Data)
		}
	}
	if head.Event != EventQueueState {
		t.Fatalf("first frame = %#v", head)
	}
	return b.String(), got
}

func TestFoldingStreamReplaysTheWholeTurn(t *testing.T) {
	s := NewFoldingStream(4, testFolder{})
	s.Session(EventTurnBegin, map[string]any{}, KeepBegin) // seq 0
	for i := 0; i < 5000; i++ {
		s.Acp(textFrame("think", "."))
	}
	s.Acp(json.RawMessage(`{"tool":1}`)) // seq 5001
	s.Acp(textFrame("say", "Hel"))       // seq 5002
	s.Acp(textFrame("say", "lo"))        // seq 5003
	s.Session(EventQueueState, map[string]any{}, KeepNone)

	text, got := replayText(t, s, -1)
	if want := "<turn_begin>[think:" + strings.Repeat(".", 5000) + "]{{\"tool\":1}}[say:Hello]"; text != want {
		t.Fatalf("replay = %.80q… (%d frames)", text, len(got))
	}
	if got[1].Seq != 5000 || got[3].Seq != 5003 {
		t.Fatalf("folded seqs = %d, %d", got[1].Seq, got[3].Seq)
	}
}

func TestFoldingStreamResumesInsideARun(t *testing.T) {
	s := NewFoldingStream(4, testFolder{})
	s.Session(EventTurnBegin, map[string]any{}, KeepBegin) // seq 0
	for _, part := range []string{"a", "b", "c", "d"} {    // seq 1..4
		s.Acp(textFrame("say", part))
	}
	s.Acp(json.RawMessage(`{"tool":1}`)) // seq 5
	s.Acp(textFrame("say", "e"))         // seq 6

	for _, tc := range []struct {
		after int
		want  string
	}{
		{after: 0, want: `[say:abcd]{{"tool":1}}[say:e]`},
		{after: 2, want: `[say:cd]{{"tool":1}}[say:e]`},
		{after: 4, want: `{{"tool":1}}[say:e]`},
		{after: 5, want: `[say:e]`},
		{after: 6, want: ``},
	} {
		if got, _ := replayText(t, s, tc.after); got != tc.want {
			t.Errorf("after %d: replay = %q, want %q", tc.after, got, tc.want)
		}
	}

	s.Session(EventTurnDone, map[string]any{}, KeepEnd)
	ch, unsub := s.Subscribe(func() (map[string]any, bool) { return map[string]any{}, true }, -1)
	defer unsub()
	if drain(t, ch, 1); len(ch) != 0 {
		t.Fatalf("ended turn still replays %d frames", len(ch))
	}
}

func TestFoldingStreamSendsLiveFramesUnfolded(t *testing.T) {
	s := NewFoldingStream(4, testFolder{})
	ch, unsub := s.Subscribe(func() (map[string]any, bool) { return map[string]any{}, false }, -1)
	defer unsub()
	drain(t, ch, 1)
	s.Session(EventTurnBegin, map[string]any{}, KeepBegin)
	s.Acp(textFrame("say", "a"))
	s.Acp(textFrame("say", "b"))
	got := drain(t, ch, 3)
	if string(got[1].Data) != string(textFrame("say", "a")) || string(got[2].Data) != string(textFrame("say", "b")) {
		t.Fatalf("live frames = %s, %s", got[1].Data, got[2].Data)
	}
}
