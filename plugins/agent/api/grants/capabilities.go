// Package grants defines the platform tools granted to an Agent.
package grants

import (
	"slices"

	"github.com/cocofhu/grasp/kernel/i18n"
	agentmsg "github.com/cocofhu/grasp/plugins/agent/messages"
)

const (
	ToolCreateSession      = "create_session"
	ToolListSessions       = "list_sessions"
	ToolSendMessage        = "send_message"
	ToolGetMessages        = "get_messages"
	ToolWorkspaceCreate    = "workspace_create"
	ToolAgentHandoff       = "agent_handoff"
	ToolListHandoffTargets = "list_handoff_targets"
	ToolAskQuestion        = "ask_question"
	ToolAskForm            = "ask_form"
	ToolShareArtifact      = "share_artifact"
	ToolPinArtifact        = "pin_artifact"
	ToolSetPreview         = "set_preview"
)

type AgentCapabilities struct {
	Tools []string `json:"tools"`
}

func IsGrantable(name string) bool { return slices.Contains(GrantableTools(), name) }

func Validate(agent string, caps *AgentCapabilities) error {
	if caps == nil {
		return nil
	}
	for _, name := range caps.Tools {
		if !IsGrantable(name) {
			return i18n.NewError(agentmsg.AgentToolUngrantable, i18n.Args{"Tool": name})
		}
	}
	return nil
}

func (c *AgentCapabilities) HasTool(name string) bool {
	return c != nil && IsGrantable(name) && slices.Contains(c.Tools, name)
}

// SessionTools limits a turn to the permitted direction of collaboration.
// Pass both flags as false for diagnostic and embedded callers.
func (c *AgentCapabilities) SessionTools(parent, side bool) *AgentCapabilities {
	if c == nil {
		return nil
	}
	out := c.Clone()
	out.Tools = slices.DeleteFunc(out.Tools, func(name string) bool {
		switch name {
		case ToolCreateSession, ToolSendMessage:
			return !parent
		case ToolListSessions, ToolGetMessages:
			return !parent && !side
		}
		return false
	})
	return out
}

func (c *AgentCapabilities) HasSessionTools() bool {
	return c.HasTool(ToolCreateSession) || c.HasTool(ToolListSessions) || c.HasTool(ToolSendMessage) || c.HasTool(ToolGetMessages)
}

// CanPreview reports whether the Agent may register a running app preview.
func (c *AgentCapabilities) CanPreview() bool {
	return c.HasTool(ToolSetPreview)
}

// Clone makes an independent grant list for editing.
func (c *AgentCapabilities) Clone() *AgentCapabilities {
	if c == nil {
		return nil
	}
	return &AgentCapabilities{Tools: slices.Clone(c.Tools)}
}

// GraspDesktopBin is where the runtime bundle installs grasp-desktop inside a
// sandbox. Absolute so CLIs started without the profile PATH still find it.
const GraspDesktopBin = "/opt/grasp-runtime/current/bin/grasp-desktop"

// GraspToolMCP is reserved for the authenticated conversation endpoint.
const GraspToolMCP = "grasp-tool"
