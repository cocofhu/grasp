package models

import "github.com/cocofhu/grasp/internal/agentcapabilities"

type (
	AgentCapabilities = agentcapabilities.AgentCapabilities
)

const (
	ToolAskQuestion        = agentcapabilities.ToolAskQuestion
	ToolAskForm            = agentcapabilities.ToolAskForm
	ToolSetArtifactPreview = agentcapabilities.ToolSetArtifactPreview
	ToolSetPreview         = agentcapabilities.ToolSetPreview
)
