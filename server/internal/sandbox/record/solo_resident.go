package record

import (
	"github.com/cocofhu/grasp/internal/lang"
	"github.com/cocofhu/grasp/internal/models"
)

// SoloRecoverySession contains the saved selection needed to resume a resident.
type SoloRecoverySession struct {
	Status                 models.SoloStatus
	Language               lang.Tag
	AppliedModelSet        bool
	AppliedModelID         string
	InitialModelID         string
	AppliedReasoningEffort string
	AppliedServiceTier     string
}

// MCPScopeBinding supplies the resident identity for a persisted Solo MCP namespace.
type MCPScopeBinding struct {
	ID       uint
	Token    string
	Status   models.SandboxStatus
	ThreadID string
	Profile  string
}
