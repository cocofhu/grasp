package models

import (
	"context"
	"time"
)

// WorkflowTurnStatus tracks one accepted delivery through its session.
//
//grasp:enum
type WorkflowTurnStatus string

const (
	WorkflowTurnQueued    WorkflowTurnStatus = "queued"
	WorkflowTurnPreparing WorkflowTurnStatus = "preparing"
	WorkflowTurnSteering  WorkflowTurnStatus = "steering"
	WorkflowTurnRunning   WorkflowTurnStatus = "running"
	WorkflowTurnSucceeded WorkflowTurnStatus = "succeeded"
	WorkflowTurnFailed    WorkflowTurnStatus = "failed"
	WorkflowTurnStopped   WorkflowTurnStatus = "stopped"
	WorkflowTurnJoined    WorkflowTurnStatus = "joined"
)

func (s WorkflowTurnStatus) Terminal() bool {
	switch s {
	case WorkflowTurnSucceeded, WorkflowTurnFailed, WorkflowTurnStopped, WorkflowTurnJoined:
		return true
	default:
		return false
	}
}

// WorkflowTurnScope names the run and node execution that own a delivery.
// Keeping the StateRun identity prevents a later visit from adopting its work.
type WorkflowTurnScope struct {
	RunID      string
	StateRunID uint
	NodeID     string
	TurnID     string
}

type workflowTurnContextKey struct{}

func (s WorkflowTurnScope) WithContext(ctx context.Context) context.Context {
	return context.WithValue(ctx, workflowTurnContextKey{}, s)
}

func WorkflowTurnScopeFromContext(ctx context.Context) WorkflowTurnScope {
	scope, _ := ctx.Value(workflowTurnContextKey{}).(WorkflowTurnScope)
	return scope
}

// WorkflowTurnResult is the durable result returned for a settled delivery.
// A joined input points at the active delivery that took it.
type WorkflowTurnResult struct {
	// UserStopped records a user interrupt independently of transport failures.
	UserStopped bool `json:"userStopped,omitempty"`
	// CompletionDigest binds the latest node_complete intent to its artifact.
	CompletionDigest string `json:"completionDigest,omitempty"`
	// FinishedAt preserves the time of a reply saved before recovery.
	FinishedAt time.Time `json:"finishedAt,omitzero"`
	// SteerClaim identifies the single attempt allowed to return a declined input.
	SteerClaim string `json:"steerClaim,omitempty"`
	// Only positive evidence of a failure before dispatch permits replay.
	NotDispatched bool              `json:"notDispatched,omitempty"`
	StartedAt     time.Time         `json:"startedAt,omitzero"`
	Text          string            `json:"text,omitempty"`
	Error         string            `json:"error,omitempty"`
	JoinedTurnID  string            `json:"joinedTurnId,omitempty"`
	Usage         *TokenUsage       `json:"usage,omitempty"`
	UsageByModel  TokenUsageByModel `json:"usageByModel,omitempty"`
}

// WorkflowTurn is the session's delivery receipt. Queued input survives a
// process restart. A settled receipt keeps the idempotency key and result even
// when the input never became a visible transcript message.
type WorkflowTurn struct {
	ID         string `gorm:"primaryKey;size:191"`
	SessionID  string `gorm:"size:191;index:idx_workflow_turn_session_status,priority:1"`
	RunID      string `gorm:"size:191;index"`
	StateRunID uint
	NodeID     string
	Status     WorkflowTurnStatus `gorm:"size:32;index:idx_workflow_turn_session_status,priority:2"`
	// ActiveSession is set only while the delivery owns the session's worker.
	ActiveSession *string `gorm:"size:191;uniqueIndex"`
	Position      int
	Payload       []byte              `gorm:"serializer:filebytes;type:text"`
	Result        *WorkflowTurnResult `gorm:"serializer:filejson"`
	CreatedAt     time.Time
	UpdatedAt     time.Time
}

func (t WorkflowTurn) Scope() WorkflowTurnScope {
	return WorkflowTurnScope{RunID: t.RunID, StateRunID: t.StateRunID, NodeID: t.NodeID, TurnID: t.ID}
}
