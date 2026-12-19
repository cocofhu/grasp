package sample

import (
	"fmt"
	"net/http"

	"github.com/cocofhu/grasp/internal/apperr"
	"github.com/cocofhu/grasp/internal/models"
	"github.com/cocofhu/grasp/internal/sessionstate"
	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

const raw = "starting"
const wrong models.SoloStatus = "running"         // want
const wrongState sessionstate.Status = "stopping" // want

type runStatusAlias = models.SoloStatus

const reexported runStatusAlias = models.SoloStatusRunning
const localAlias runStatusAlias = reexported
const wrongAlias runStatusAlias = "running" // want

func usesErrorCodes() {
	_ = apperr.New(400, "x_y", "m", nil) // want
	_ = apperr.New(400, apperr.RequestInvalid, "m", nil)
}

func usesEnums(chat models.SoloSession, tool struct{ Kind models.WorkspaceToolKind }, db *gorm.DB, n int) {
	_ = chat.Status == "running" // want
	switch chat.Status {
	case "error": // want
	}
	_ = models.SoloStatus("starting")                                               // want
	_ = models.SoloStatus("run" + "ning")                                           // want
	_ = chat.Status == raw                                                          // want
	_ = []models.SoloMessageStatus{"running"}                                       // want
	_ = tool.Kind == "agent_handoff"                                                // want
	db.Where("status = ?", "running")                                               // want
	db.Where("kind = ?", "agent_handoff")                                           // want
	db.Where("name = ? AND status NOT IN ?", "output", []string{"running"})         // want
	db.Where("note = '?' AND solo_sessions.\"status\" = ?", "starting")             // want
	db.Where("status IN (?, ?)", models.SoloStatusRunning, "error")                 // want
	db.First(&chat, "status = ?", "running")                                        // want
	db.Update("status", "running")                                                  // want
	_ = map[string]any{"status": "cancelled"}                                       // want
	_ = gin.H{"kind": "agent_handoff"}                                              // want
	_ = "SELECT * FROM solo_sessions WHERE status = 'starting'"                     // want
	_ = "SELECT * FROM solo_sessions WHERE \"status\" NOT IN ('starting', 'error')" // want

	var sb struct{ Status string }
	const sandboxRunning = "running"
	_ = sb.Status == sandboxRunning
	_ = chat.Status == models.SoloStatusRunning
	db.Where("title = ?", "chat")
	db.Where("name = ?", "output")
	db.Where("status = ?", models.SoloStatusStarting)
	db.Where("status = ?", string(models.SoloStatusStarting))
	db.Where("status NOT IN ?", []models.SoloStatus{models.SoloStatusRunning, models.SoloStatusStopped})
	_ = map[string]any{"type": "agent_handoff"}
	_ = gin.H{"kind": models.WorkspaceToolHandoff}
	_ = map[string]any{"status": "agent_handoff"}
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

func comparesEnumFields(row sampleRow, ptr *sampleRow, local string, chat models.SoloSession, request *http.Request) {
	type runStatus = models.SoloStatus
	var status runStatus = models.SoloStatusRunning
	_ = (row.Status) == string(status) // want
	_ = string(status) != ptr.Status   // want
	switch row.Status {
	case string(models.SoloStatusRunning), // want
		string(models.SoloStatusError): // want
	}
	type promoted struct{ *sampleRow }
	var embedded promoted
	_ = embedded.Status == string(models.SoloStatusRunning) // want
	var anonymous struct{ Status string }
	_ = anonymous.Status == string(models.SoloStatusRunning) // want
	type plain = string
	_ = row.Status == plain(models.SoloStatusRunning) // want

	_ = local == string(models.SoloStatusRunning)
	_ = chat.Status == models.SoloStatusRunning
	_ = request.Method == string(models.SoloStatusRunning)
	type distinct string
	var other struct{ Status distinct }
	_ = string(other.Status) == string(models.SoloStatusRunning)
}

func comparesStringFunction(row sampleRow) {
	string := func(status models.SoloStatus) string { return fmt.Sprint(status) }
	_ = row.Status == string(models.SoloStatusRunning)
}

func usesBareLiterals(s string, row sampleRow) {
	m := map[string]any{}
	m["status"] = "running"     // want
	m["kind"] = "agent_handoff" // want
	m["status"] = models.SoloStatusRunning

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
	_ = v == models.SoloStatusRunning // want
	_ = models.SoloStatusRunning != v // want
	switch v {
	case models.WorkspaceToolHandoff: // want
	case "x", models.WorkspaceToolCreate: // want
	}

	type value interface{ any }
	type status = models.SoloStatus
	var wrapped value
	var typed status
	_ = typed == wrapped // want

	_ = v == string(models.SoloStatusRunning)
	_ = v == "x"
	_ = v == nil
	_ = v.(models.SoloStatus) == models.SoloStatusRunning
	switch v.(type) {
	case models.WorkspaceToolKind:
	}
	switch v {
	case string(models.WorkspaceToolHandoff):
	}
}
