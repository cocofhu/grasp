// Package tools binds the MCP actions and descriptions owned by the agent-loop plugin.
package tools

import (
	"context"

	"github.com/cocofhu/grasp/kernel/i18n"
	agentloopmsg "github.com/cocofhu/grasp/plugins/agent-loop/messages"
	"github.com/cocofhu/grasp/plugins/agent/api/grants"
	toolapi "github.com/cocofhu/grasp/plugins/agent/api/tool"
)

type Inputs struct {
	CreateSession toolapi.Handler `cap:"agent-loop.create-session"`
	ListSessions  toolapi.Handler `cap:"agent-loop.list-sessions"`
	SendMessage   toolapi.Handler `cap:"agent-loop.send-message"`
	GetMessages   toolapi.Handler `cap:"agent-loop.get-messages"`
}

func Bind(in Inputs) []toolapi.Tool {
	return []toolapi.Tool{
		bind(toolapi.Tool{Name: grants.ToolCreateSession, Group: toolapi.Base, Call: in.CreateSession, Metadata: sessionSpec(agentloopmsg.ToolSpecCreateSession), OmitBody: "session"}),
		bind(toolapi.Tool{Name: grants.ToolListSessions, Group: toolapi.Base, Call: in.ListSessions, Metadata: sessionSpec(agentloopmsg.ToolSpecListSessions), OmitBody: "session"}),
		bind(toolapi.Tool{Name: grants.ToolSendMessage, Group: toolapi.Base, Call: in.SendMessage, Metadata: sessionSpec(agentloopmsg.ToolSpecSendMessage), OmitBody: "session"}),
		bind(toolapi.Tool{Name: grants.ToolGetMessages, Group: toolapi.Base, Call: in.GetMessages, Metadata: sessionSpec(agentloopmsg.ToolSpecGetMessages), OmitBody: "session"}),
	}
}

func bind(tool toolapi.Tool) toolapi.Tool {
	if tool.Call == nil {
		tool.Metadata = nil
		tool.Call = func(context.Context, toolapi.Invocation) (string, bool) {
			return "workspace tool permission denied", true
		}
	}
	return tool
}

func sessionSpec(key i18n.Key) toolapi.Metadata {
	return func(l i18n.Tag) map[string]any {
		str := func(n int) map[string]any { return map[string]any{"type": "string", "minLength": 1, "maxLength": n} }
		props := map[string]any{}
		schema := map[string]any{"type": "object", "additionalProperties": false, "properties": props}
		switch key {
		case agentloopmsg.ToolSpecCreateSession:
			props["requestId"], props["agentName"], props["title"] = str(128), str(128), str(120)
			props["modelId"], props["configurationId"] = str(191), str(191)
			schema["required"] = []string{"agentName", "requestId"}
		case agentloopmsg.ToolSpecSendMessage:
			props["sessionId"], props["message"], props["requestId"] = str(64), str(grants.HandoffPromptLimit), str(128)
			schema["required"] = []string{"sessionId", "message", "requestId"}
		case agentloopmsg.ToolSpecGetMessages:
			props["sessionId"], props["after"] = str(64), str(191)
			props["limit"] = map[string]any{"type": "integer", "minimum": 1, "maximum": 50, "default": 20}
			schema["required"] = []string{"sessionId"}
		}
		return map[string]any{"description": i18n.Text(l, key, nil), "inputSchema": schema}
	}
}
