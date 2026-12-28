package provider

import "testing"

func TestExternalActionDispatch(t *testing.T) {
	for tool, want := range map[string]string{
		"mcp__mail__send_email": "send", "grasp-tool_send_artifact": "send",
		"send_artifact": "send", "send_message": "send", "mcp__grasp-tool__create_session": "handoff", "publish_package": "publish",
		"mcp__send_email__read": "", "get_artifact": "", "send_email ...": "",
		"shell": "", "": "", "mcp__send_artifact": "",
	} {
		u := map[string]any{"title": "send_email", "rawInput": "publish_release"}
		MarkDispatch(u, tool)
		if value, ok := u["externalAction"]; ok != (want != "") || (ok && value != want) {
			t.Errorf("tool %q got %v, want %q", tool, u, want)
		}
	}
}
