package sample

import (
	"fmt"

	"github.com/cocofhu/grasp/internal/models"
	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

const raw = "queued"
const wrong models.RunStatus = "running" // want

func usesEnums(run models.Run, node models.Node, db *gorm.DB, n int) {
	_ = run.Status == "running" // want
	switch run.Status {
	case "failed": // want
	}
	_ = models.RunStatus("queued")                                          // want
	_ = models.RunStatus("run" + "ning")                                    // want
	_ = run.Status == raw                                                   // want
	_ = []models.NodeRunStatus{"running"}                                   // want
	_ = node.Type == "agent"                                                // want
	db.Where("status = ?", "running")                                       // want
	db.Where("node_type = ?", "agent")                                      // want
	db.Where("name = ? AND status NOT IN ?", "output", []string{"running"}) // want
	db.Where("note = '?' AND runs.\"status\" = ?", "queued")                // want
	db.Where("status IN (?, ?)", models.RunStatusRunning, "failed")         // want
	db.First(&run, "status = ?", "running")                                 // want
	db.Update("status", "running")                                          // want
	_ = map[string]any{"status": "cancelled"}                               // want
	_ = gin.H{"node_type": "agent"}                                         // want
	_ = "SELECT * FROM runs WHERE status = 'queued'"                        // want
	_ = "SELECT * FROM runs WHERE \"status\" NOT IN ('queued', 'failed')"   // want

	var sb struct{ Status string }
	_ = sb.Status == "running"
	_ = run.Status == models.RunStatusRunning
	db.Where("purpose = ?", "run")
	db.Where("name = ?", "output")
	db.Where("status = ?", models.RunStatusQueued)
	db.Where("status = ?", string(models.RunStatusQueued))
	db.Where("status NOT IN ?", []models.RunStatus{models.RunStatusRunning, models.RunStatusWaitingHuman})
	_ = map[string]any{"type": "agent"}
	_ = gin.H{"node_type": models.NodeTypeAgent}
	_ = map[string]any{"status": "agent"}
	_ = fmt.Sprintf("running %d", n)
}
