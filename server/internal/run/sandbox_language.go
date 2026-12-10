package run

import (
	"github.com/cocofhu/grasp/internal/lang"
	"github.com/cocofhu/grasp/internal/models"
)

// SandboxAgentLanguage reads the frozen language of a node or shared Run sandbox.
func (s *Service) SandboxAgentLanguage(runID, nodeID string) lang.Tag {
	var run models.Run
	if runID == "" || s.db.Select("id", "graph").First(&run, "id = ?", runID).Error != nil {
		return lang.Default
	}
	if nodeID == "" {
		return run.Graph.AgreedLanguage()
	}
	return run.Graph.NodeLanguage(nodeID)
}
