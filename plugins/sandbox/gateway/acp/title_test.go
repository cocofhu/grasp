package acp

import (
	"encoding/json"
	"slices"
	"testing"
)

func TestReplyKeepsTitleOutOfMessage(t *testing.T) {
	p := NewReply()
	for _, update := range []string{
		`{"sessionUpdate":"session_info_update","title":"First"}`,
		`{"sessionUpdate":{"type":"session_info_update","title":" Updated "}}`,
		`{"sessionUpdate":"session_info_update","title":"Updated"}`,
		`{"sessionUpdate":"session_info_update","title":" "}`,
		`{"sessionUpdate":"tool_call","title":"Shell","toolCallId":"shell"}`,
		`{"sessionUpdate":"subagent","title":"Child"}`,
	} {
		p.Add(json.RawMessage(`{"op":"event","data":{"type":"session_update","update":` + update + `}}`))
	}
	if got := p.SessionTitles(); !slices.Equal(got, []string{"First", "Updated"}) || p.Text() != "" {
		t.Fatalf("titles %q, text %q", got, p.Text())
	}
}
