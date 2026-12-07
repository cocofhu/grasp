// Package api contains the Run module's transport-neutral contracts.
package api

import "github.com/cocofhu/grasp/internal/lang"

// SandboxRecoveryRun holds the saved execution inputs for one sandbox node.
type SandboxRecoveryRun struct {
	ID           string
	WorkflowID   string
	WorkflowName string
	Cancelled    bool
	Node         *SandboxRecoveryNode
	Repos        []SandboxRecoveryRepo
}

// SandboxRecoveryNode describes the matching node in the Run's frozen graph.
type SandboxRecoveryNode struct {
	ID           string
	Type         string
	Config       map[string]any
	Capabilities *SandboxRecoveryCapabilities
	Language     lang.Tag
}

type SandboxRecoveryRepo struct {
	Position    int
	ProjectID   string
	Name        string
	RepoURL     string
	RepoDirName string
	Branch      string
}

type SandboxRecoveryCapabilities struct {
	Interaction string
	Review      bool
	Tools       []string
	Reads       []string
	Writes      []SandboxRecoveryProduct
	MaxRounds   int
}

type SandboxRecoveryProduct struct {
	Schema   string
	Required bool
}

// SandboxRecoveryRoute is the visit's applied model selection, when present.
type SandboxRecoveryRoute struct {
	Applied         bool
	ConfigurationID string
	ModelID         string
	ReasoningEffort string
	ServiceTier     string
}
