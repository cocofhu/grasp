package gateshare

import (
	"context"

	"github.com/cocofhu/grasp/internal/models"
	"github.com/cocofhu/grasp/internal/run/sharefacts"
)

// RunReader reads run snapshots and resolves the effective node on a snapshot.
type RunReader interface {
	Run(ctx context.Context, id string) (sharefacts.Run, error)
	RefreshRun(ctx context.Context, id string, current sharefacts.Run) (sharefacts.Run, error)
	Runs(ctx context.Context, ids []string) ([]sharefacts.Run, error)
	EffectiveNode(ctx context.Context, run sharefacts.Run, nodeID string) *models.Node
}

// GateReader reads the gate visit bound to a decision link.
type GateReader interface {
	Gate(ctx context.Context, id uint) (sharefacts.Gate, error)
	LatestGate(ctx context.Context, runID, nodeID string) (sharefacts.Gate, error)
}

// ReviewReader reads conversation visits and their node state.
type ReviewReader interface {
	Review(ctx context.Context, runID, nodeID string, iteration int) (sharefacts.Conversation, error)
	LatestReview(ctx context.Context, runID, nodeID string) (sharefacts.Conversation, error)
	LatestState(ctx context.Context, runID, nodeID string, iteration int) (models.NodeRunStatus, error)
}

// RunReaders holds the independent run, gate and review queries share needs.
type RunReaders struct {
	Runs    RunReader
	Gates   GateReader
	Reviews ReviewReader
}

func (s *Service) runContext() context.Context {
	return s.db.For(context.Background()).Statement.Context
}
