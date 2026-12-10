package models

import "github.com/cocofhu/grasp/internal/agentcapabilities"

type (
	AgentCapabilities = agentcapabilities.AgentCapabilities
	ProductWrite      = agentcapabilities.ProductWrite
)

const (
	ToolAskQuestion        = agentcapabilities.ToolAskQuestion
	ToolAskForm            = agentcapabilities.ToolAskForm
	ToolSetArtifactPreview = agentcapabilities.ToolSetArtifactPreview
	ToolSetPreview         = agentcapabilities.ToolSetPreview
	ToolUpdatePlanStatus   = agentcapabilities.ToolUpdatePlanStatus

	SchemaClarifiedRequirement = agentcapabilities.SchemaClarifiedRequirement
	SchemaPlan                 = agentcapabilities.SchemaPlan
	SchemaResearch             = agentcapabilities.SchemaResearch
	SchemaRootCause            = agentcapabilities.SchemaRootCause
	SchemaImplementationResult = agentcapabilities.SchemaImplementationResult
	SchemaTestResult           = agentcapabilities.SchemaTestResult
	SchemaReview               = agentcapabilities.SchemaReview
	SchemaMergeRequest         = agentcapabilities.SchemaMergeRequest
	SchemaPreflight            = agentcapabilities.SchemaPreflight
	SchemaPage                 = agentcapabilities.SchemaPage
)
