// Package api defines the workflow engine's session execution port.
package api

import (
	"context"
	"encoding/json"
	"errors"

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
	Scope      TurnScope
	Status     string
	Reply      *TurnReply
	Artifacts  []ArtifactRevision
	Completion json.RawMessage
}

type Event = chatsession.Event
type SteerOutcome = chatsession.SteerOutcome

// ErrSessionCapacity indicates that the session is waiting for an available
// execution environment. The scheduler can retry admission without retrying
// the Agent visit.
var ErrSessionCapacity = errors.New("workflow session capacity unavailable")

// Sessions is implemented by the session layer and bound at the server entry
// point. Open is idempotent by run, including across server restarts.
type Sessions interface {
	Open(context.Context, SessionSpec) (Session, error)
	Get(ctx context.Context, id string) (Session, error)
}

type Session interface {
	ID() string
	UseAgent(ctx context.Context, agent string) error
	Submit(context.Context, Turn) (turnID string, err error)
	// Result queries persisted delivery state. Events are for progress only.
	Result(ctx context.Context, turnID string) (*TurnResult, error)
	ReadArtifact(ctx context.Context, revision ArtifactRevision) (content string, found bool, err error)
	Events(ctx context.Context, after int) (<-chan Event, func(), error)
	Cancel(context.Context) error
	Close(context.Context) error
}

type ReopenableSession interface {
	Reopen(context.Context) error
}

// QueueSession uses the same pending items as the attached Solo conversation.
type QueueSession interface {
	RemoveQueued(turnID string) error
	ReorderQueued(turnIDs []string) error
	SteerQueued(ctx context.Context, turnID string) (SteerOutcome, error)
	CancelTurn(ctx context.Context, clearQueue bool) error
}
