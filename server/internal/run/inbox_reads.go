package run

import (
	"github.com/cocofhu/grasp/internal/models"
	"gorm.io/gorm"
)

// pendingGateScope restricts to unresolved gates whose node is still
// waiting_human on a non-terminal run. Dangling unresolved rows after the node
// left waiting must not re-enter the approvals inbox or context.
func pendingGateScope(db *gorm.DB) *gorm.DB {
	return db.Joins("JOIN runs ON runs.id = gates.run_id").
		Joins("JOIN state_runs ON state_runs.run_id = gates.run_id AND state_runs.node_id = gates.node_id AND state_runs.iteration = gates.iteration").
		Where("gates.resolved = ? AND state_runs.status = ? AND runs.status NOT IN ?",
			false, models.NodeRunStatusWaitingHuman, models.TerminalRunStatuses())
}

// PendingGates preserves the approvals inbox ordering and tag predicate.
func (s *Service) PendingGates(wf string, tags []string) []models.Gate {
	q := pendingGateScope(s.db)
	if wf != "" {
		q = q.Where("runs.workflow_id = ?", wf)
	}
	q = applyRunTagsFilter(q, "runs.tags", tags)
	var gates []models.Gate
	q.Order("gates.requested_at desc").Find(&gates)
	return gates
}

// PendingGateAt reports whether this visit still has an actionable gate.
func (s *Service) PendingGateAt(runID, nodeID string, iteration int) bool {
	var gate models.Gate
	return pendingGateScope(s.db).
		Where("gates.run_id = ? AND gates.node_id = ? AND gates.iteration = ?",
			runID, nodeID, iteration).
		First(&gate).Error == nil
}

// PendingInboxConversations reads the original open conversation candidates.
func (s *Service) PendingInboxConversations(tags []string) []models.ReactConversation {
	var convs []models.ReactConversation
	s.db.Joins("JOIN runs ON runs.id = react_conversations.run_id").
		Where("react_conversations.done = ? AND runs.status NOT IN ?", false, models.TerminalRunStatuses()).
		Scopes(func(db *gorm.DB) *gorm.DB { return applyRunTagsFilter(db, "runs.tags", tags) }).
		Order("react_conversations.id asc").
		Find(&convs)
	return convs
}

// StartingInboxVisits reads the original in-flight Agent visit candidates.
func (s *Service) StartingInboxVisits(tags []string) []models.StateRun {
	var states []models.StateRun
	s.db.Model(&models.StateRun{}).
		Joins("JOIN runs ON runs.id = state_runs.run_id").
		Where("state_runs.node_type = ? AND state_runs.status = ? AND runs.status NOT IN ?",
			models.NodeTypeAgent, models.NodeRunStatusRunning, models.TerminalRunStatuses()).
		Scopes(func(db *gorm.DB) *gorm.DB { return applyRunTagsFilter(db, "runs.tags", tags) }).
		Order("state_runs.id asc").
		Find(&states)
	return states
}
