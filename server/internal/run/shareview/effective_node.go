package shareview

import (
	"context"

	"github.com/cocofhu/grasp/internal/models"
	"github.com/cocofhu/grasp/internal/run/sharefacts"
	"gorm.io/gorm"
)

func (l Lookup) EffectiveNode(_ context.Context, run sharefacts.Run, nodeID string) *models.Node {
	return EffectiveNode(l.db, run, nodeID)
}

// EffectiveNode applies review caps for a live manual visit. It uses the
// supplied graph and falls back to its raw node if the visit lookup fails.
func EffectiveNode(db *gorm.DB, run sharefacts.Run, nodeID string) *models.Node {
	node := run.Graph.FindNode(nodeID)
	if node == nil || db == nil || node.Caps == nil || node.Caps.Clarify() || node.Caps.Review {
		return node
	}
	var sr models.StateRun
	if db.Select("id", "iteration", "status", "mode").
		Where("run_id = ? AND node_id = ?", run.ID, nodeID).
		Order("iteration desc, id desc").First(&sr).Error != nil {
		return node
	}
	if !models.ManualVisitLive(sr, sr.Iteration) {
		return node
	}
	cp := *node
	cp.Caps = models.ManualReviewCaps(node.Caps)
	return &cp
}
