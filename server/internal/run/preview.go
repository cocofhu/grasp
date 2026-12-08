package run

import "github.com/cocofhu/grasp/internal/models"

func (s *Service) NodeCanPreview(runID, nodeID string) (bool, error) {
	var run models.Run
	if err := s.db.Select("graph").Where("id = ?", runID).First(&run).Error; err != nil {
		return false, err
	}
	n := run.Graph.FindNode(nodeID)
	return n != nil && n.Caps.CanPreview(), nil
}

func (s *Service) PreviewWorkflow(runID string) (workflowID, workflowName string) {
	var run models.Run
	s.db.Select("workflow_id", "workflow_name").First(&run, "id = ?", runID)
	return run.WorkflowID, run.WorkflowName
}
