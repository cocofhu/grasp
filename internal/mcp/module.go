package mcp

import (
	"context"
	"slices"

	"github.com/cocofhu/grasp/internal/agentcapabilities"
	toolapi "github.com/cocofhu/grasp/internal/mcp/toolreg/api"
	"github.com/cocofhu/grasp/internal/mcp/toolreg/provider/artifact"
	"github.com/cocofhu/grasp/internal/mcp/toolreg/provider/file"
	"github.com/cocofhu/grasp/internal/mcp/toolreg/provider/history"
	"github.com/cocofhu/grasp/internal/mcp/toolreg/provider/interaction"
	"github.com/cocofhu/grasp/internal/mcp/toolreg/provider/preview"
	"github.com/cocofhu/grasp/internal/mcp/toolreg/provider/workspace"
)

func newToolRegistry(host *Host) *toolapi.Registry {
	registry := &toolapi.Registry{}
	register := func(provider toolapi.ProviderName, tools []toolapi.Tool) {
		selected := slices.DeleteFunc(tools, func(t toolapi.Tool) bool { return !agentcapabilities.IsGrantable(string(t.Name)) })
		if len(selected) > 0 {
			registry.Register(provider, selected)
		}
	}
	register(toolapi.Workspaces, workspace.Tools(host.workspaceHandler(agentcapabilities.ToolWorkspaceCreate), host.workspaceHandler(agentcapabilities.ToolAgentHandoff)))
	register(toolapi.Artifacts, artifact.Tools(artifact.Actions{
		WriteArtifact:       bindTool(host.toolWriteArtifact),
		ReadArtifact:        bindTool(host.toolReadArtifact),
		ListArtifacts:       bindTool(host.toolListArtifacts),
		UploadImageArtifact: bindTool(host.toolUploadImageArtifact),
	}))
	register(toolapi.History, history.Tools(history.Actions{
		GetHistory:    bindTool(host.getConversationHistory),
		ReadReference: bindTool(host.readReference),
	}))
	register(toolapi.Interaction, interaction.Tools(interaction.Actions{
		AskQuestion: bindTool(host.toolAskQuestion),
		AskForm:     bindTool(host.toolAskForm),
	}))
	register(toolapi.Preview, preview.Tools(preview.Actions{
		SetPreview:         bindTool(host.toolSetPreview),
		SetArtifactPreview: bindTool(host.toolSetArtifactPreview),
	}))
	register(toolapi.File, file.Tools(file.Actions{
		SendFile:           bindNamedTool(host.runFileTool, "send_file"),
		UploadFileArtifact: bindNamedTool(host.runFileTool, "upload_file_artifact"),
		SendArtifact:       bindNamedTool(host.runFileTool, "send_artifact"),
	}))
	registry.Freeze()
	return registry
}

func bindTool(call func(sessionID, token string, args map[string]any) (string, bool)) toolapi.Handler {
	return func(_ context.Context, invocation toolapi.Invocation) (string, bool) {
		return call(invocation.SessionID, invocation.Token, invocation.Arguments)
	}
}

func bindNamedTool(call func(sessionID, token, name string, args map[string]any) (string, bool), name toolapi.ToolName) toolapi.Handler {
	return func(_ context.Context, invocation toolapi.Invocation) (string, bool) {
		return call(invocation.SessionID, invocation.Token, string(name), invocation.Arguments)
	}
}
