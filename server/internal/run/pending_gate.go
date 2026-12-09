package run

import runapi "github.com/cocofhu/grasp/internal/run/api"

// PendingGateDetail presents the current gate using the same actionable-gate query.
func (s *Service) PendingGateDetail(runID string) (runapi.PendingGateDetail, bool) {
	gate, found := s.PendingGate(runID)
	if !found {
		return runapi.PendingGateDetail{}, false
	}
	return runapi.PendingGateDetail{
		RunID: gate.RunID, NodeID: gate.NodeID, Iteration: gate.Iteration,
		WorkflowID: gate.WorkflowID, WorkflowName: gate.WorkflowName,
		Title: gate.Title, BodyMd: gate.BodyMd, Actions: gate.Actions, Form: gate.Form,
		UpstreamNodeID: gate.UpstreamNodeID, UpstreamIteration: gate.UpstreamIteration,
		RequestedAt: gate.RequestedAt,
	}, true
}
