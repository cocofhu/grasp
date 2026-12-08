package api

import (
	"time"

	"github.com/cocofhu/grasp/internal/run/sharefacts"
	workflowgraph "github.com/cocofhu/grasp/internal/workflowgraph/models"
)

// InboxRun is run metadata used to label pending items and locate their nodes.
type InboxRun struct {
	ID           string
	WorkflowID   string
	WorkflowName string
	Title        string
	Tags         []string
	Graph        workflowgraph.Graph
	StartedAt    time.Time
}

// InboxGate contains the gate facts that the inbox displays.
type InboxGate struct {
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

// InboxConversation contains the visit identity and its pending dialogue facts.
type InboxConversation struct {
	RunID        string
	NodeID       string
	Iteration    int
	MessageTimes []string
	Done         bool
	Takeover     bool
}

// InboxVisit identifies a node execution and the values shown in its context.
type InboxVisit struct {
	RunID     string
	NodeID    string
	Iteration int
	Status    string
	StartedAt *time.Time
	Outputs   map[string]any
}
