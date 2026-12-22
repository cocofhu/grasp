// Package agentcapabilities defines the platform tools granted to an Agent.
package agentcapabilities

import (
	"slices"

	"github.com/cocofhu/grasp/internal/prompts"
)

const (
	ToolWorkspaceCreate    = "workspace_create"
	ToolAgentHandoff       = "agent_handoff"
	ToolAskQuestion        = "ask_question"
	ToolAskForm            = "ask_form"
	ToolSetArtifactPreview = "set_artifact_preview"
	ToolSetPreview         = "set_preview"
)

var GrantableTools = []string{ToolAskQuestion, ToolAskForm, ToolSetArtifactPreview, ToolSetPreview, ToolAgentHandoff, ToolWorkspaceCreate,
	"read_artifact", "write_artifact", "list_artifacts", "upload_image_artifact", "get_history", "read_reference", "send_file", "upload_file_artifact", "send_artifact",
}

type AgentCapabilities struct {
	Tools []string `json:"tools"`
}

func Validate(agent string, caps *AgentCapabilities) error {
	if caps == nil {
		return nil
	}
	for _, name := range caps.Tools {
		if !slices.Contains(GrantableTools, name) {
			return prompts.NewError(prompts.AgentToolUngrantable, prompts.Args{"Tool": name})
		}
	}
	return nil
}

func (c *AgentCapabilities) HasTool(name string) bool {
	return c != nil && slices.Contains(c.Tools, name)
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
