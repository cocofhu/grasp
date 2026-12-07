package services

import (
	"github.com/cocofhu/grasp/internal/models"
	"github.com/cocofhu/grasp/internal/run/sharefacts"
	"github.com/cocofhu/grasp/internal/run/shareview"
	"gorm.io/gorm"
)

// EffectiveNode is the manual-aware accessor for a run node read from the
// persisted graph: when the node's latest visit is a live user takeover it
// returns a copy whose caps are models.ManualReviewCaps (review semantics);
// otherwise the graph node itself. nil when the node does not exist. Use it
// wherever a reader decides "is this a review session" from raw graph caps
// (share links, embed, MCP active-node fallback) so a takeover session
// behaves exactly like a review node.
func EffectiveNode(db *gorm.DB, run models.Run, nodeID string) *models.Node {
	return shareview.EffectiveNode(nil, db, sharefacts.Run{ID: run.ID, Status: run.Status, Graph: run.Graph}, nodeID)
}

// EffectiveNode is the RunService form of services.EffectiveNode.
func (s *RunService) EffectiveNode(run models.Run, nodeID string) *models.Node {
	return EffectiveNode(s.db, run, nodeID)
}
