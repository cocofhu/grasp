package models

import workflowgraph "github.com/cocofhu/grasp/internal/workflowgraph/models"

// RunStatus is Run.Status. The nonzero values are persisted and part of the
// public API.
//
//grasp:enum
type RunStatus string

const (
	// RunStatusUnknown is the zero value, used when a run could not be loaded.
	RunStatusUnknown      RunStatus = ""
	RunStatusQueued       RunStatus = "queued"
	RunStatusRunning      RunStatus = "running"
	RunStatusWaitingHuman RunStatus = "waiting_human"
	RunStatusCompleted    RunStatus = "completed"
	RunStatusFailed       RunStatus = "failed"
	RunStatusCancelled    RunStatus = "cancelled"
)

// Valid reports whether s is a known run status.
func (s RunStatus) Valid() bool {
	switch s {
	case RunStatusQueued, RunStatusRunning, RunStatusWaitingHuman,
		RunStatusCompleted, RunStatusFailed, RunStatusCancelled:
		return true
	case RunStatusUnknown:
	}
	return false
}

// IsTerminal reports whether the run has finished.
func (s RunStatus) IsTerminal() bool {
	switch s {
	case RunStatusCompleted, RunStatusFailed, RunStatusCancelled:
		return true
	case RunStatusUnknown, RunStatusQueued, RunStatusRunning, RunStatusWaitingHuman:
	}
	return false
}

// IsActive reports whether the run is executing or parked for a human.
func (s RunStatus) IsActive() bool {
	return s == RunStatusRunning || s == RunStatusWaitingHuman
}

// TerminalRunStatuses returns the final run statuses for SQL IN filters.
func TerminalRunStatuses() []RunStatus {
	return []RunStatus{RunStatusCompleted, RunStatusFailed, RunStatusCancelled}
}

// NodeRunStatus is StateRun.Status, the status of a single node visit.
// Persisted values are part of the public API.
//
//grasp:enum
type NodeRunStatus string

const (
	// NodeRunStatusUnknown is the zero value, used when there is no visit.
	NodeRunStatusUnknown      NodeRunStatus = ""
	NodeRunStatusRunning      NodeRunStatus = "running"
	NodeRunStatusWaitingHuman NodeRunStatus = "waiting_human"
	NodeRunStatusCompleted    NodeRunStatus = "completed"
	NodeRunStatusFailed       NodeRunStatus = "failed"
	NodeRunStatusCancelled    NodeRunStatus = "cancelled"
	NodeRunStatusSkipped      NodeRunStatus = "skipped"
	// NodeRunStatusPending is API-only and describes a node the run has not reached.
	NodeRunStatusPending NodeRunStatus = "pending"
	// NodeRunStatusPaused is an engine outcome. The visit row records
	// NodeRunStatusWaitingHuman instead.
	NodeRunStatusPaused NodeRunStatus = "paused"
)

// Valid reports whether s is a recognized status for the public node-status
// view. It includes NodeRunStatusPending and excludes engine-only outcomes.
func (s NodeRunStatus) Valid() bool {
	switch s {
	case NodeRunStatusPending, NodeRunStatusRunning, NodeRunStatusWaitingHuman,
		NodeRunStatusCompleted, NodeRunStatusFailed, NodeRunStatusSkipped, NodeRunStatusCancelled:
		return true
	case NodeRunStatusUnknown, NodeRunStatusPaused:
	}
	return false
}

// IsTerminal reports whether the visit has ended, including a skipped node.
func (s NodeRunStatus) IsTerminal() bool {
	switch s {
	case NodeRunStatusCompleted, NodeRunStatusFailed, NodeRunStatusCancelled, NodeRunStatusSkipped:
		return true
	case NodeRunStatusUnknown, NodeRunStatusRunning, NodeRunStatusWaitingHuman, NodeRunStatusPending, NodeRunStatusPaused:
	}
	return false
}

// IsActive reports whether the visit is executing or parked for a human.
func (s NodeRunStatus) IsActive() bool {
	return s == NodeRunStatusRunning || s == NodeRunStatusWaitingHuman
}

// NodeState is a node's live state as reported by takeover and the run's
// current-node view.
//
//grasp:enum
type NodeState string

const (
	NodeStateRunning      NodeState = "running"
	NodeStateStopping     NodeState = "stopping"
	NodeStateWaitingHuman NodeState = "waiting_human"
	NodeStateBusy         NodeState = "busy"
	// NodeStateEntering is a selected automatic successor whose visit is yet to start.
	NodeStateEntering NodeState = "entering"
)

type NodeType = workflowgraph.NodeType

const (
	NodeTypeInput     = workflowgraph.NodeTypeInput
	NodeTypeOutput    = workflowgraph.NodeTypeOutput
	NodeTypeSetVar    = workflowgraph.NodeTypeSetVar
	NodeTypeBranch    = workflowgraph.NodeTypeBranch
	NodeTypeAgent     = workflowgraph.NodeTypeAgent
	NodeTypeHumanGate = workflowgraph.NodeTypeHumanGate
)

// NodeMode identifies automatic or manual execution in StateRun.Mode.
//
//grasp:enum
type NodeMode string

const (
	NodeModeUnset  NodeMode = ""
	NodeModeAuto   NodeMode = "auto"
	NodeModeManual NodeMode = "manual"
)
