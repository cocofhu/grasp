package models

import (
	"time"

	"github.com/cocofhu/grasp/internal/clicatalog"
)

// ChatExecution freezes the route used for one assistant turn. It describes
// the selected execution; UsageByModel separately reports models actually used.
type ChatExecution struct {
	AgentName       string             `json:"agentName"`
	Backend         clicatalog.Backend `json:"backend"`
	ConfigurationID string             `json:"configurationId,omitempty"`
	ModelID         string             `json:"modelId,omitempty"`
	ReasoningEffort string             `json:"reasoningEffort,omitempty"`
	ServiceTier     string             `json:"serviceTier,omitempty"`
	StartedAt       time.Time          `json:"startedAt"`
}
