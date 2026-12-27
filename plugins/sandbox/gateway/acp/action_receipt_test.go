package acp

import (
	"encoding/json"
	"fmt"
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

func TestActionProjectionPreservesPosition(t *testing.T) {
	for _, tc := range []struct {
		update string
		seq    int
	}{
		{`"status":"in_progress","externalAction":"send"`, 5},
		{`"status":"completed","result":"delivered"`, 6},
	} {
		raw := json.RawMessage(fmt.Sprintf(`{"op":"event","opId":"one","turnSeq":%d,"data":{"type":"session_update","update":{"sessionUpdate":"tool_call_update","toolCallId":"id","rawInput":"secret",%s}}}`, tc.seq, tc.update))
		call, projected := ActionFrame(raw, "one")
		if call.Kind == turn.ActionSend {
			projected = ActionStart("one", call, raw)
		}
		var envelope struct{ TurnSeq int }
		if err := json.Unmarshal(projected, &envelope); err != nil || envelope.TurnSeq != tc.seq || strings.Contains(string(projected), "secret") {
			t.Fatalf("bad projection %s: %v", projected, err)
		}
		again, result := ActionFrame(projected, "one")
		if again != call || again.CallID != "id" || tc.seq == 6 && !strings.Contains(string(result), "delivered") {
			t.Fatalf("lost call: %+v %s", again, result)
		}
	}
}

func TestActionReceiptFirstResult(t *testing.T) {
	const op = "operation"
	event := func(pos int, fields string) json.RawMessage {
		return json.RawMessage(fmt.Sprintf(`{"op":"event","opId":"operation","turnSeq":%d,"data":{"type":"session_update","update":{"sessionUpdate":"tool_call_update","toolCallId":"one",%s}}}`, pos, fields))
	}
	start := event(1, `"status":"in_progress","externalAction":"send","durationMs":71`)
	first := event(2, `"status":"completed","rawOutput":{"number":9007199254740993}`)
	const conflict = `"status":"failed","rawOutput":"superseding","rawInput":"private"`
	_, receipt := ActionFrame(first, op)
	if len(receipt) == 0 || string(ActionReceiptAt(op, receipt, event(2, conflict))) != string(receipt) {
		t.Fatal("same-position retry lost the first receipt")
	}
	marker := ActionReceiptAt(op, receipt, event(3, conflict))
	var pos struct{ TurnSeq int }
	f := decodeFrame(marker)
	if err := json.Unmarshal(marker, &pos); err != nil || pos.TurnSeq != 3 || f.OpID != op || f.ev.Type != bridgeEventSessionUpdate || len(f.ev.Update) != 0 {
		t.Fatal("duplicate notification changed the next position", err)
	}
	if strings.Contains(string(marker), "private") || strings.Contains(string(marker), "superseding") {
		t.Fatal("duplicate included private fields or replacement result")
	}
	for _, raw := range []json.RawMessage{first, receipt} {
		reply := NewReply()
		reply.Add(start)
		reply.Add(raw)
		reply.Add(marker)
		calls := reply.r.ToolCalls
		if len(calls) != 1 || calls[0].ID != "one" || calls[0].DurationMs != 71 || string(calls[0].RawOutput) != `{"number":9007199254740993}` {
			t.Fatalf("changed business result: %+v", calls)
		}
	}
}
