// Package grants defines the platform tools granted to an Agent.
package grants

import (
	"slices"

	"github.com/cocofhu/grasp/kernel/i18n"
	agentmsg "github.com/cocofhu/grasp/plugins/agent/messages"
)

const (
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

// WithoutHandoffTargets removes project discovery from a local or embedded scope.
// Never edit a shared Agent's grants in place.
func (c *AgentCapabilities) WithoutHandoffTargets() *AgentCapabilities {
	if !c.HasTool(ToolListHandoffTargets) {
		return c
	}
	out := c.Clone()
	out.Tools = slices.DeleteFunc(out.Tools, func(name string) bool { return name == ToolListHandoffTargets })
	return out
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
