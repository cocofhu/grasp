package sample

import (
	"fmt"
	"net/http"

	"github.com/cocofhu/grasp/internal/apperr"
	"github.com/cocofhu/grasp/internal/models"
	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

const raw = "queued"
const wrong models.RunStatus = "running" // want

type runStatusAlias = models.RunStatus

const reexported runStatusAlias = models.RunStatusRunning
const localAlias runStatusAlias = reexported
const wrongAlias runStatusAlias = "running" // want

func usesErrorCodes() {
	_ = apperr.New(400, "x_y", "m", nil) // want
	_ = apperr.New(400, apperr.RequestInvalid, "m", nil)
}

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
	const sandboxRunning = "running"
	_ = sb.Status == sandboxRunning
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

//grasp:enum
type sampleKind string

const sampleFile sampleKind = "file"

//grasp:enum
type nonStringEnum int // want

type sampleRow struct {
	Status string
	Kind   string
	Name   string
}

func comparesEnumFields(row sampleRow, ptr *sampleRow, local string, run models.Run, request *http.Request) {
	type runStatus = models.RunStatus
	var status runStatus = models.RunStatusRunning
	_ = (row.Status) == string(status) // want
	_ = string(status) != ptr.Status   // want
	switch row.Status {
	case string(models.RunStatusRunning), // want
		string(models.RunStatusFailed): // want
	}
	type promoted struct{ *sampleRow }
	var embedded promoted
	_ = embedded.Status == string(models.RunStatusRunning) // want
	var anonymous struct{ Status string }
	_ = anonymous.Status == string(models.RunStatusRunning) // want
	type plain = string
	_ = row.Status == plain(models.RunStatusRunning) // want

	_ = local == string(models.RunStatusRunning)
	_ = run.Status == models.RunStatusRunning
	_ = request.Method == string(models.RunStatusRunning)
	type distinct string
	var other struct{ Status distinct }
	_ = string(other.Status) == string(models.RunStatusRunning)
}

func comparesStringFunction(row sampleRow) {
	string := func(status models.RunStatus) string { return fmt.Sprint(status) }
	_ = row.Status == string(models.RunStatusRunning)
}

func usesBareLiterals(s string, row sampleRow) {
	m := map[string]any{}
	m["status"] = "running"  // want
	m["node_type"] = "agent" // want
	m["status"] = models.RunStatusRunning

	_ = s == "tool_call" // want
	_ = "assistant" != s // want
	switch s {
	case "user": // want
	}
	_ = s == "."
	_ = s == "image/png"
	_ = s == ""
	const externalStop = "end_turn"
	_ = s == externalStop

	row.Status = "saving"       // want
	_ = sampleRow{Kind: "file"} // want
	_ = sampleRow{Name: "file"}
	_ = row
}

func comparesInterfaces() {
	var v any
	_ = v == models.RunStatusRunning // want
	_ = models.RunStatusRunning != v // want
	switch v {
	case models.NodeTypeAgent: // want
	case "x", models.NodeTypeHumanGate: // want
	}

	type value interface{ any }
	type status = models.RunStatus
	var wrapped value
	var typed status
	_ = typed == wrapped // want

	_ = v == string(models.RunStatusRunning)
	_ = v == "x"
	_ = v == nil
	_ = v.(models.RunStatus) == models.RunStatusRunning
	switch v.(type) {
	case models.NodeType:
	}
	switch v {
	case string(models.NodeTypeAgent):
	}
}
