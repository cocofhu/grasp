package acp

import (
	"encoding/json"
	"os"
	"reflect"
	"strings"
	"testing"

	"github.com/cocofhu/grasp/kernel/i18n"
	messageapi "github.com/cocofhu/grasp/plugins/conversation/records/api/message"
)

func steerTexts(parts []messageapi.AcpPart) []string {
	var out []string
	for _, p := range parts {
		if p.Kind == messageapi.AcpPartSteer && strings.TrimSpace(p.Text) != "" {
			out = append(out, strings.TrimSpace(p.Text))
		}
	}
	return out
}

func steerFrames(raw ...string) []json.RawMessage {
	out := make([]json.RawMessage, len(raw))
	for i, r := range raw {
		out[i] = json.RawMessage(r)
	}
	return out
}

func timelineParts(t *testing.T, events []messageapi.AcpEvent) []messageapi.AcpPart {
	t.Helper()
	for _, ev := range events {
		if ev.Kind == messageapi.AcpKindTimeline {
			return ev.Parts
		}
	}
	t.Fatalf("no timeline: %+v", events)
	return nil
}

func TestUserSteerIsATimelineStep(t *testing.T) {
	chunk := func(text string) string {
		return `{"op":"event","data":{"type":"session_update","update":{"sessionUpdate":"agent_message_chunk","content":{"type":"text","text":"` + text + `"}}}}`
	}
	steer := func(text string) string {
		return `{"op":"event","data":{"type":"user_steer","opId":"g-1","steerId":"s","text":"` + text + `"}}`
	}
	events := AggregateFrames(steerFrames(chunk("first"), steer("also this"), steer("and that"), steer(" "), chunk(" done")))
	got := timelineParts(t, events)
	want := []messageapi.AcpPart{
		{Kind: "message", Text: "first"},
		{Kind: messageapi.AcpPartSteer, Text: "also this"},
		{Kind: messageapi.AcpPartSteer, Text: "and that"},
		{Kind: "message", Text: " done"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("parts = %+v", got)
	}
	if s := steerTexts(got); !reflect.DeepEqual(s, []string{"also this", "and that"}) {
		t.Fatalf("steers = %v", s)
	}

	// A same-turn segment boundary keeps the steer on the open row.
	events = AggregateFrames(steerFrames(steer("keep me"), chunk("a"), `{"op":"event","data":{"type":"turn_segment"}}`, chunk("b")))
	if s := steerTexts(timelineParts(t, events)); !reflect.DeepEqual(s, []string{"keep me"}) {
		t.Fatalf("steers after a segment = %v", s)
	}
}

func TestLiveTurnRecordsUserSteer(t *testing.T) {
	c := &ACPClient{}
	res := &ChatResult{}
	raw := json.RawMessage(`{"op":"event","opId":"g-1","data":{"type":"user_steer","text":"live steer","createdAt":"2026-10-28T08:01:09.123456789Z"}}`)
	c.dispatchEventData(raw, res)
	want := []messageapi.AcpPart{{Kind: messageapi.AcpPartSteer, Text: "live steer", CreatedAt: "2026-10-28T08:01:09.123456789Z"}}
	for _, events := range [][]messageapi.AcpEvent{res.AcpEvents(), AggregateFrames([]json.RawMessage{raw})} {
		if got := timelineParts(t, events); !reflect.DeepEqual(got, want) {
			t.Fatalf("steers = %+v, want %+v", got, want)
		}
	}
}

func TestAttachmentOnlySteerIsRecorded(t *testing.T) {
	data := `{"type":"user_steer","opId":"g-1","text":" ","fileNames":["diagram.pdf"],"imageURLs":["data:image/png;base64,AAAA"]}`
	want := []string{"[attachments] diagram.pdf, 1 image"}

	replayed := AggregateFrames(steerFrames(`{"op":"event","data":` + data + `}`))
	if s := steerTexts(timelineParts(t, replayed)); !reflect.DeepEqual(s, want) {
		t.Fatalf("replayed steers = %v", s)
	}
	if got := timelineParts(t, replayed)[0].ImageURLs; !reflect.DeepEqual(got, []string{"data:image/png;base64,AAAA"}) {
		t.Fatalf("replayed steer images = %v", got)
	}
	res := &ChatResult{}
	(&ACPClient{}).dispatchEventData(json.RawMessage(`{"op":"event","opId":"g-1","data":`+data+`}`), res)
	if s := steerTexts(timelineParts(t, res.AcpEvents())); !reflect.DeepEqual(s, want) {
		t.Fatalf("live steers = %v", s)
	}
	if got := timelineParts(t, res.AcpEvents())[0].ImageURLs; !reflect.DeepEqual(got, []string{"data:image/png;base64,AAAA"}) {
		t.Fatalf("live steer images = %v", got)
	}
}

// The conversation plugin's acpUnpack.test.ts uses the same fixture to keep
// live user_steer rendering and the persisted timeline in sync.
const steerTextFixture = "../../../conversation/web/lib/conversation/__fixtures__/steer_text.json"

func TestSteerTextNamesItsAttachments(t *testing.T) {
	raw, err := os.ReadFile(steerTextFixture)
	if err != nil {
		t.Fatal(err)
	}
	var cases []struct {
		Lang  i18n.Tag `json:"lang"`
		Event struct {
			Text      string   `json:"text"`
			FileNames []string `json:"fileNames"`
			ImageURLs []string `json:"imageURLs"`
		} `json:"event"`
		Want string `json:"want"`
	}
	if err := json.Unmarshal(raw, &cases); err != nil || len(cases) == 0 {
		t.Fatalf("fixture: %d cases, err %v", len(cases), err)
	}
	for _, c := range cases {
		e := c.Event
		l := i18n.OrDefault(c.Lang)
		if got := messageapi.SteerText(l, e.Text, e.FileNames, len(e.ImageURLs)); got != c.Want {
			t.Errorf("SteerText(%s, %q, %v, %d) = %q, want %q", l, e.Text, e.FileNames, len(e.ImageURLs), got, c.Want)
		}
	}
}

// English Agents record the attachment line in English, both live and when
// their frames are read back.
func TestAttachmentOnlySteerInEnglish(t *testing.T) {
	data := `{"type":"user_steer","opId":"g-1","text":" ","fileNames":["diagram.pdf"],"imageURLs":["data:image/png;base64,AAAA"]}`
	frame := `{"op":"event","data":` + data + `}`
	want := []string{"[attachments] diagram.pdf, 1 image"}
	if s := steerTexts(timelineParts(t, AggregateFrames(steerFrames(frame)))); !reflect.DeepEqual(s, want) {
		t.Fatalf("replayed steers = %v", s)
	}
	reply := NewReply()
	reply.Add(json.RawMessage(frame))
	if s := reply.Steers(); !reflect.DeepEqual(s, want) {
		t.Fatalf("reply steers = %v", s)
	}
	c := (&ACPClient{})
	res := &ChatResult{}
	c.dispatchEventData(json.RawMessage(`{"op":"event","opId":"g-1","data":`+data+`}`), res)
	if s := steerTexts(timelineParts(t, res.AcpEvents())); !reflect.DeepEqual(s, want) {
		t.Fatalf("live steers = %v", s)
	}
}
