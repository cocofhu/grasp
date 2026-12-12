package main

import (
	"errors"

	preview "github.com/cocofhu/grasp/internal/preview"

	runmodule "github.com/cocofhu/grasp/internal/run"

	"github.com/cocofhu/grasp/internal/lang"
	"github.com/cocofhu/grasp/internal/mcp"
	"github.com/cocofhu/grasp/internal/models"

	"gorm.io/gorm"
)

// wireArtifactMCPPersistence restores active-node capabilities and language when a sandbox
// calls another replica or the server restarts. Solo namespaces have no Run
// row: resolve their current resident sandbox and session instead.
// Authorization itself is owned by each namespace's ScopeSource.
func wireArtifactMCPPersistence(host *mcp.Host, db *gorm.DB, runs *runmodule.Service, preview *preview.Service) {
	host.SetActiveNodeSource(func(runID string) (string, *models.AgentCapabilities, lang.Tag, bool) {
		var run models.Run
		if err := db.Select("id", "status", "graph", "session_flow").First(&run, "id = ?", runID).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				if _, caps, language, ok := preview.SoloMCPBinding(runID); ok {
					return "solo", caps, language, true
				}
			}
			return "", nil, lang.Default, false
		}
		// Resolve MCP capabilities from the durable cursor even between visits.
		nodeID := ""
		if run.SessionFlow != nil {
			nodeID = run.SessionFlow.NodeID
		} else {
			nodeID = runs.CurrentNodeIDs([]models.Run{run})[runID]
		}
		if n := run.Graph.FindNode(nodeID); n != nil {
			return nodeID, n.Caps, n.EffectiveLanguage(), true
		}
		return "", nil, lang.Default, false
	})
}
