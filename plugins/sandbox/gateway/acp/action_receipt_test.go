package acp

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/cocofhu/grasp/plugins/conversation/records/api/turn"
)

func TestActionFrame(t *testing.T) {
	event := func(fields string) json.RawMessage {
		return json.RawMessage(`{"op":"event","opId":"one","data":{"type":"session_update","update":{"sessionUpdate":"tool_call","toolCallId":"id","title":"send_email","rawInput":"secret",` + fields + `}}}`)
	}
	dispatch := event(`"status":"in_progress","externalAction":"send"`)
	if call, receipt := ActionFrame(dispatch, "one"); call.CallID != "id" || call.Kind != turn.ActionSend || receipt != nil {
		t.Fatal("missing dispatch")
	}
	if call, _ := ActionFrame(dispatch, "other"); call.CallID != "" {
		t.Fatal("foreign operation")
	}
	for _, fields := range []string{
		`"status":"in_progress","kind":"read"`,
		`"status":"pending","externalAction":"send"`,
		`"status":"failed","content":"worker exited"`,
		`"status":"completed","rawOutput":null`,
		`"status":"completed","content":[]`,
		`"status":"failed","result":{}`,
	} {
		if call, receipt := ActionFrame(event(fields), "one"); call.Kind != turn.ActionNone || receipt != nil {
			t.Errorf("spurious evidence for %s", fields)
		}
	}
	_, result := ActionFrame(event(`"status":"failed","result":{"order":9007199254740993}`), "one")
	if !strings.Contains(string(result), "9007199254740993") || strings.Contains(string(result), "secret") || strings.Contains(string(result), "send_email") {
		t.Fatalf("receipt: %s", result)
	}
}
