package run

import (
	"errors"
	"net/http"

	"gorm.io/gorm"

	"github.com/cocofhu/grasp/internal/apperr"
	"github.com/cocofhu/grasp/internal/models"
)

func (s *Service) NodeCanPreview(runID, nodeID string) (bool, error) {
	var run models.Run
	if err := s.db.Select("graph").Where("id = ?", runID).First(&run).Error; err != nil {
		return false, err
	}
	n := run.Graph.FindNode(nodeID)
	return n != nil && n.Caps.CanPreview(), nil
}

func (s *Service) PreviewWorkflow(runID string) (workflowID, workflowName string, err error) {
	var run models.Run
	err = s.db.Select("workflow_id", "workflow_name").First(&run, "id = ?", runID).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return "", "", apperr.New(http.StatusNotFound, apperr.RunNotFound, "run not found", nil)
	}
	return run.WorkflowID, run.WorkflowName, err
}
