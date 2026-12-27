package provider

import "strings"

// ExternalAction classifies a machine tool ID from an execution event.
// Display titles, command lines and model suggestions are never inputs.
func ExternalAction(tool string) string {
	if name, ok := strings.CutPrefix(tool, "mcp__"); ok {
		_, tool, _ = strings.Cut(name, "__")
	}
	tool = strings.TrimPrefix(tool, "grasp-tool_")
	switch tool {
	case "send_email", "send_message", "send_file", "send_artifact":
		return "send"
	case "publish_release", "publish_package":
		return "publish"
	case "agent_handoff":
		return "handoff"
	}
	return ""
}

func MarkDispatch(update map[string]any, tool string) {
	if kind := ExternalAction(tool); kind != "" {
		update["externalAction"] = kind
	}
}
