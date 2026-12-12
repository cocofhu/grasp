package run

import (
	"gorm.io/gorm"

	"github.com/cocofhu/grasp/internal/models"
	runapi "github.com/cocofhu/grasp/internal/run/api"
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
func (s *Service) PendingGates(wf string, tags []string) []runapi.InboxGate {
	q := pendingGateScope(s.db)
	if wf != "" {
		q = q.Where("runs.workflow_id = ?", wf)
	}
	q = applyRunTagsFilter(q, "runs.tags", tags)
	var gates []models.Gate
	q.Order("gates.requested_at desc").Find(&gates)
	items := make([]runapi.InboxGate, len(gates))
	for i, gate := range gates {
		items[i] = runapi.InboxGate{
			RunID: gate.RunID, NodeID: gate.NodeID, Iteration: gate.Iteration,
			WorkflowID: gate.WorkflowID, WorkflowName: gate.WorkflowName,
			Title: gate.Title, BodyMd: gate.BodyMd, Actions: gate.Actions, Form: gate.Form,
			UpstreamNodeID: gate.UpstreamNodeID, UpstreamIteration: gate.UpstreamIteration,
			RequestedAt: gate.RequestedAt,
		}
	}
	return items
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
func (s *Service) PendingInboxConversations(tags []string) []runapi.InboxConversation {
	var convs []models.ReactConversation
	s.db.Joins("JOIN runs ON runs.id = react_conversations.run_id").
		Where("react_conversations.done = ? AND runs.status NOT IN ?", false, models.TerminalRunStatuses()).
		Scopes(func(db *gorm.DB) *gorm.DB { return applyRunTagsFilter(db, "runs.tags", tags) }).
		Order("react_conversations.id asc").
		Find(&convs)
	return inboxConversationFacts(convs)
}

// StartingInboxVisits reads the original in-flight Agent visit candidates.
func (s *Service) StartingInboxVisits(tags []string) []runapi.InboxVisit {
	var states []models.StateRun
	s.db.Model(&models.StateRun{}).
		Joins("JOIN runs ON runs.id = state_runs.run_id").
		Where("state_runs.node_type = ? AND state_runs.status = ? AND runs.status NOT IN ?",
			models.NodeTypeAgent, models.NodeRunStatusRunning, models.TerminalRunStatuses()).
		Scopes(func(db *gorm.DB) *gorm.DB { return applyRunTagsFilter(db, "runs.tags", tags) }).
		Order("state_runs.id asc").
		Find(&states)
	return inboxVisitFacts(states)
}

// InboxRuns returns the original current metadata for the selected run IDs.
func (s *Service) InboxRuns(runIDs []string) []runapi.InboxRun {
	var rows []models.Run
	s.db.Where("id IN ?", runIDs).Find(&rows)
	runs := make([]runapi.InboxRun, len(rows))
	for i, row := range rows {
		runs[i] = runapi.InboxRun{
			ID: row.ID, WorkflowID: row.WorkflowID, WorkflowName: row.WorkflowName,
			Title: row.Title, Tags: row.Tags, Graph: row.Graph, StartedAt: row.StartedAt,
		}
	}
	return runs
}

// InboxConversationVisits returns which visits have a conversation, including closed ones.
func (s *Service) InboxConversationVisits(runIDs []string) []runapi.InboxConversation {
	var rows []models.ReactConversation
	s.db.Select("run_id", "node_id", "iteration").Where("run_id IN ?", runIDs).Find(&rows)
	return inboxConversationFacts(rows)
}

func inboxConversationFacts(rows []models.ReactConversation) []runapi.InboxConversation {
	conversations := make([]runapi.InboxConversation, len(rows))
	for i, row := range rows {
		times := make([]string, len(row.Messages))
		for j, message := range row.Messages {
			times[j] = message.At
		}
		conversations[i] = runapi.InboxConversation{
			RunID: row.RunID, NodeID: row.NodeID, Iteration: row.Iteration,
			MessageTimes: times, Done: row.Done, Takeover: row.Takeover,
		}
	}
	return conversations
}

// InboxVisitStatus reads the last row for exactly one visit.
func (s *Service) InboxVisitStatus(runID, nodeID string, iteration int) (models.NodeRunStatus, bool) {
	var row models.StateRun
	err := s.db.Where("run_id = ? AND node_id = ? AND iteration = ?", runID, nodeID, iteration).
		Order("id desc").First(&row).Error
	return row.Status, err == nil
}

// InboxRunVisitStatuses returns visit statuses in overwrite order for the inbox.
func (s *Service) InboxRunVisitStatuses(runID string) []runapi.InboxVisit {
	var states []models.StateRun
	s.db.Select("id", "node_id", "iteration", "status").
		Where("run_id = ?", runID).Order("iteration asc, id asc").Find(&states)
	return inboxVisitFacts(states)
}

// InboxNodeVisits returns the selected node's visits in execution order.
func (s *Service) InboxNodeVisits(runID, nodeID string) []runapi.InboxVisit {
	var states []models.StateRun
	s.db.Where("run_id = ? AND node_id = ?", runID, nodeID).
		Order("iteration asc, id asc").Find(&states)
	return inboxVisitFacts(states)
}

func inboxVisitFacts(rows []models.StateRun) []runapi.InboxVisit {
	visits := make([]runapi.InboxVisit, len(rows))
	for i, row := range rows {
		visits[i] = runapi.InboxVisit{
			RunID: row.RunID, NodeID: row.NodeID, Iteration: row.Iteration,
			Status: string(row.Status), StartedAt: row.StartedAt, Outputs: row.Outputs,
		}
	}
	return visits
}

// IsInboxClarificationStarting reports a running clarify visit before its first dialogue exists.
func (s *Service) IsInboxClarificationStarting(runID, nodeID string, iteration int) bool {
	var run models.Run
	if err := s.db.Select("id", "status", "graph").First(&run, "id = ?", runID).Error; err != nil {
		return false
	}
	if run.Status.IsTerminal() {
		return false
	}
	var count int64
	s.db.Model(&models.ReactConversation{}).
		Where("run_id = ? AND node_id = ? AND iteration = ?", runID, nodeID, iteration).Count(&count)
	if count > 0 {
		return false
	}
	status, found := s.InboxVisitStatus(runID, nodeID, iteration)
	if !found || status != models.NodeRunStatusRunning {
		return false
	}
	node := run.Graph.FindNode(nodeID)
	return node != nil && node.Caps.Clarify()
}

// IsInboxClarificationPending reports a non-terminal run with an open dialogue and a waiting visit.
func (s *Service) IsInboxClarificationPending(runID, nodeID string, iteration int) bool {
	var conv models.ReactConversation
	if err := s.db.Where("run_id = ? AND node_id = ? AND iteration = ? AND done = ?",
		runID, nodeID, iteration, false).First(&conv).Error; err != nil {
		return false
	}
	run, ok := s.Get(runID)
	if !ok || run.Status.IsTerminal() {
		return false
	}
	status, found := s.InboxVisitStatus(runID, nodeID, iteration)
	return found && status == models.NodeRunStatusWaitingHuman
}

// InboxClarifyContext loads the selected conversation, then its current run for the HTTP projection.
func (s *Service) InboxClarifyContext(runID, nodeID string, iteration int) (models.ReactConversation, models.Run, bool) {
	var conv models.ReactConversation
	if err := s.db.Where("run_id = ? AND node_id = ? AND iteration = ?", runID, nodeID, iteration).
		First(&conv).Error; err != nil {
		return models.ReactConversation{}, models.Run{}, false
	}
	run, ok := s.Get(runID)
	if !ok {
		return models.ReactConversation{}, models.Run{}, false
	}
	return conv, run, true
}
