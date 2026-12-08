package services

import (
	"github.com/cocofhu/grasp/internal/models"
)

// soloAskRunID is the MCP run namespace of a Solo sandbox ("" when unknown).
func (s *SoloService) soloAskRunID(sandboxID uint) string {
	if s.sbx == nil || s.sbx.soloScope == nil || sandboxID == 0 {
		return ""
	}
	sb, err := s.sbx.Get(sandboxID)
	if err != nil {
		return ""
	}
	return sb.RunID
}

// takeSoloAsks returns and clears what the Agent raised through ask_question
// and ask_form on the Solo node.
func (s *SoloService) takeSoloAsks(runID string) ([]models.ReactQuestion, []models.ReactForm) {
	if runID == "" {
		return nil, nil
	}
	return s.sbx.soloScope.TakeSoloAsks(runID)
}
