package session

import (
	"github.com/cocofhu/grasp/internal/models"
)

// takeSoloAsks returns and clears what the Agent raised through ask_question
// and ask_form on the Solo node.
func (s *SoloService) takeSoloAsks(runID string) ([]models.ReactQuestion, []models.ReactForm) {
	if runID == "" {
		return nil, nil
	}
	return s.sbx.TakeSandboxAsks(runID)
}
