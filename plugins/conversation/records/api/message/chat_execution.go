package message

import (
	"errors"
	"time"

	"github.com/cocofhu/grasp/plugins/agent/catalog/api/clicatalog"
)

// ErrExecutionLost detaches a local observer without cancelling the guest operation.
var ErrExecutionLost = errors.New("cannot confirm execution lease")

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
