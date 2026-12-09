package api

import (
	"time"

	"github.com/cocofhu/grasp/internal/run/sharefacts"
)

// PendingGateDetail is the decision data shown for a run awaiting a gate.
type PendingGateDetail struct {
	RunID             string
	NodeID            string
	Iteration         int
	WorkflowID        string
	WorkflowName      string
	Title             string
	BodyMd            string
	Actions           []sharefacts.GateAction
	Form              []sharefacts.GateField
	UpstreamNodeID    string
	UpstreamIteration int
	RequestedAt       time.Time
}
