package session

import (
	"github.com/cocofhu/grasp/internal/models"
)

// takeSoloAsks returns and clears what the Agent raised through ask_question
// and ask_form for the active session.
func (s *SoloService) takeSoloAsks(sessionID string) ([]models.ReactQuestion, []models.ReactForm) {
	if sessionID == "" {
		return nil, nil
	}
	return s.sbx.TakeSandboxAsks(sessionID)
}
