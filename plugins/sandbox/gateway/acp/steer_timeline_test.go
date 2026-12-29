package acp

import (
	"encoding/json"
	"os"
	"reflect"
	"testing"

	"github.com/cocofhu/grasp/kernel/i18n"
	messageapi "github.com/cocofhu/grasp/plugins/conversation/records/api/message"
)

func TestSteersPreserveReplyBoundariesAndInputOrder(t *testing.T) {
	reply := foldFrames(
		updateFrame(`{"sessionUpdate":"agent_message_chunk","content":{"text":"first"}}`),
		`{"op":"event","data":{"type":"user_steer","text":"also this"}}`,
		`{"op":"event","data":{"type":"user_steer","text":"and that"}}`,
		`{"op":"event","data":{"type":"user_steer","text":" "}}`,
		updateFrame(`{"sessionUpdate":"agent_message_chunk","content":{"text":"done"}}`),
		`{"op":"event","data":{"type":"turn_segment"}}`,
		updateFrame(`{"sessionUpdate":"agent_message_chunk","content":{"text":"next"}}`),
	)
	if reply.Text() != "first\n\ndone\n\nnext" || !reflect.DeepEqual(reply.Steers(), []string{"also this", "and that"}) {
		t.Fatalf("reply %q with steers %v", reply.Text(), reply.Steers())
	}
}

func TestLiveTurnRecordsUserSteer(t *testing.T) {
	c := &ACPClient{}
	// The browser builds both live and replayed timelines from the recorded frame.
	raw := json.RawMessage(`{"op":"event","opId":"g-1","data":{"type":"user_steer","text":"live steer","createdAt":"2026-10-28T08:01:09.123456789Z","steerAttachments":[]}}`)
	recorded := c.recordSteerAttachments(raw)
	var part messageapi.AcpPart
	if err := json.Unmarshal(decodeFrame(recorded).Data, &part); err != nil {
		t.Fatal(err)
	}
	if part.CreatedAt != "2026-10-28T08:01:09.123456789Z" {
		t.Fatalf("recorded steer time = %q", part.CreatedAt)
	}
	res := &ChatResult{}
	c.dispatchEventData(recorded, res)
	replay := NewReply()
	replay.Add(recorded)
	for _, steers := range [][]string{res.Steers, replay.Steers()} {
		if !reflect.DeepEqual(steers, []string{"live steer"}) {
			t.Fatalf("steers = %v", steers)
		}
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
	reply := NewReply()
	reply.Add(json.RawMessage(frame))
	if s := reply.Steers(); !reflect.DeepEqual(s, want) {
		t.Fatalf("reply steers = %v", s)
	}
	c := (&ACPClient{})
	res := &ChatResult{}
	c.dispatchEventData(json.RawMessage(`{"op":"event","opId":"g-1","data":`+data+`}`), res)
	if s := res.Steers; !reflect.DeepEqual(s, want) {
		t.Fatalf("live steers = %v", s)
	}
}
