package models

import "github.com/cocofhu/grasp/plugins/agent/api/grants"

type (
	AgentCapabilities = grants.AgentCapabilities
)

const (
	ToolAskQuestion        = grants.ToolAskQuestion
	ToolAskForm            = grants.ToolAskForm
	ToolSetArtifactPreview = grants.ToolSetArtifactPreview
	ToolSetPreview         = grants.ToolSetPreview
)
