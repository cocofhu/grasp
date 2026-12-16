// Package api defines the workflow engine's session execution port.
package api

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/cocofhu/grasp/internal/agentcapabilities"
	"github.com/cocofhu/grasp/internal/chatsession"
	"github.com/cocofhu/grasp/internal/conversationwire"
	"github.com/cocofhu/grasp/internal/lang"
	"github.com/cocofhu/grasp/internal/repository"
	ledgerapi "github.com/cocofhu/grasp/internal/tokenledger/api"
)

type SessionSpec struct {
	RunID, UserID, Title, AgentName string
	Language                        lang.Tag
	Repos                           []repository.SessionRepo
	ModelID, ConfigurationID        string
	ReasoningEffort, ServiceTier    string
}

type Turn struct {
	RunID, NodeID, RequestID string
	Instruction              string
	InstructionImages        []conversationwire.Image
	AllowCompletion          bool
	Capabilities             *agentcapabilities.AgentCapabilities
	Language                 lang.Tag
	StateRunID               uint
	Message                  conversationwire.Input
	Annotations              []conversationwire.Annotation
}

type ArtifactRevision struct {
	ArtifactID string
	Name       string
	Revision   int
}

type TurnScope struct {
	RunID, NodeID, TurnID string
	StateRunID            uint
}

type TurnReply struct {
	Text, Error, JoinedTurnID string
	Usage                     *ledgerapi.Usage
	UsageByModel              map[string]ledgerapi.ModelUsage
}

type TurnResult struct {
	// Only positive evidence that the Agent was not invoked permits full replay.
	NotDispatched bool
	UserStopped   bool
	// StartedAt is the persisted dispatch after preparation, zero for inputs that never ran.
	StartedAt time.Time
	// SettledAt is the persisted finish time, independent of recovery and polling.
	SettledAt  time.Time
	Scope      TurnScope
	Status     string
	Reply      *TurnReply
	Artifacts  []ArtifactRevision
	Completion json.RawMessage
}

type Event = chatsession.Event

// ErrSessionCapacity indicates that the session is waiting for an available
// execution environment. The scheduler can retry admission without retrying
// the Agent visit.
var ErrSessionCapacity = errors.New("workflow session capacity unavailable")

// Sessions is implemented by the session layer and bound at the server entry
// point. Open is idempotent by run, including across server restarts.
type Sessions interface {
	// CanSupplement checks the controlling delivery in the caller's run
	// transaction. It must not submit work or drive queue recovery.
	CanSupplement(ctx context.Context, sessionID string, target TurnScope) (bool, error)
	ValidateInput(agent string, input Turn) error
	Open(context.Context, SessionSpec) (Session, error)
	Get(ctx context.Context, id string) (Session, error)
	// ByRun returns nil if no session was created. It never admits a sandbox.
	ByRun(ctx context.Context, runID string) (Session, error)
}

type Session interface {
	ID() string
	UseAgent(ctx context.Context, agent string, language lang.Tag) error
	Submit(context.Context, Turn) (turnID string, err error)
	// Result queries persisted delivery state. Events are for progress only.
	Result(ctx context.Context, turnID string) (*TurnResult, error)
	ReadArtifact(ctx context.Context, revision ArtifactRevision) (content string, found bool, err error)
	Events(ctx context.Context, after int) (<-chan Event, func(), error)
	Cancel(context.Context) error
	Close(context.Context) error
}

// StatusSession reads only the scope, status and start time for a group of
// outstanding deliveries. A terminal status still requires the full Result.
type StatusSession interface {
	TurnStatuses(context.Context, []string) (map[string]*TurnResult, error)
}

// RequestSession resolves a lost submission acknowledgement without sending new work.
type RequestSession interface {
	SubmittedID(ctx context.Context, requestID string) (string, error)
}

type ReopenableSession interface {
	Reopen(context.Context) error
}

// QueueSession can stop a single turn independently from ending the run.
type QueueSession interface {
	CancelTurn(ctx context.Context, clearQueue bool) error
}
