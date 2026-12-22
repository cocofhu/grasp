package sample

import (
	"fmt"
	"net/http"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"

	"github.com/cocofhu/grasp/internal/apperr"
	conversationschema "github.com/cocofhu/grasp/plugins/conversation/records/schema"
	"github.com/cocofhu/grasp/internal/models"
	"github.com/cocofhu/grasp/internal/sessionstate"
)

const raw = "starting"
const wrong models.ConversationStatus = "running" // want
const wrongState sessionstate.Status = "closing"  // want

type runStatusAlias = models.ConversationStatus

const reexported runStatusAlias = models.ConversationStatusRunning
const localAlias runStatusAlias = reexported
const wrongAlias runStatusAlias = "running" // want

func usesErrorCodes() {
	_ = apperr.New(400, "x_y", "m", nil) // want
	_ = apperr.New(400, apperr.RequestInvalid, "m", nil)
}

func usesEnums(chat conversationschema.Conversation, tool struct{ Kind models.WorkspaceToolKind }, db *gorm.DB, n int) {
	_ = chat.Status == "running" // want
	switch chat.Status {
	case "error": // want
	}
	_ = models.ConversationStatus("starting")                                       // want
	_ = models.ConversationStatus("run" + "ning")                                   // want
	_ = chat.Status == raw                                                          // want
	_ = []models.ConversationMessageStatus{"running"}                               // want
	_ = tool.Kind == "agent_handoff"                                                // want
	db.Where("status = ?", "running")                                               // want
	db.Where("kind = ?", "agent_handoff")                                           // want
	db.Where("name = ? AND status NOT IN ?", "output", []string{"running"})         // want
	db.Where("note = '?' AND conversations.\"status\" = ?", "starting")             // want
	db.Where("status IN (?, ?)", models.ConversationStatusRunning, "error")         // want
	db.First(&chat, "status = ?", "running")                                        // want
	db.Update("status", "running")                                                  // want
	_ = map[string]any{"status": "cancelled"}                                       // want
	_ = gin.H{"kind": "agent_handoff"}                                              // want
	_ = "SELECT * FROM conversations WHERE status = 'starting'"                     // want
	_ = "SELECT * FROM conversations WHERE \"status\" NOT IN ('starting', 'error')" // want

	var sb struct{ Status string }
	const sandboxRunning = "running"
	_ = sb.Status == sandboxRunning
	_ = chat.Status == models.ConversationStatusRunning
	db.Where("title = ?", "chat")
	db.Where("name = ?", "output")
	db.Where("status = ?", models.ConversationStatusStarting)
	db.Where("status = ?", string(models.ConversationStatusStarting))
	db.Where("status NOT IN ?", []models.ConversationStatus{models.ConversationStatusRunning, models.ConversationStatusClosed})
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

func comparesEnumFields(row sampleRow, ptr *sampleRow, local string, chat conversationschema.Conversation, request *http.Request) {
	type runStatus = models.ConversationStatus
	var status runStatus = models.ConversationStatusRunning
	_ = (row.Status) == string(status) // want
	_ = string(status) != ptr.Status   // want
	switch row.Status {
	case string(models.ConversationStatusRunning), // want
		string(models.ConversationStatusError): // want
	}
	type promoted struct{ *sampleRow }
	var embedded promoted
	_ = embedded.Status == string(models.ConversationStatusRunning) // want
	var anonymous struct{ Status string }
	_ = anonymous.Status == string(models.ConversationStatusRunning) // want
	type plain = string
	_ = row.Status == plain(models.ConversationStatusRunning) // want

	_ = local == string(models.ConversationStatusRunning)
	_ = chat.Status == models.ConversationStatusRunning
	_ = request.Method == string(models.ConversationStatusRunning)
	type distinct string
	var other struct{ Status distinct }
	_ = string(other.Status) == string(models.ConversationStatusRunning)
}

func comparesStringFunction(row sampleRow) {
	string := func(status models.ConversationStatus) string { return fmt.Sprint(status) }
	_ = row.Status == string(models.ConversationStatusRunning)
}

func usesBareLiterals(s string, row sampleRow) {
	m := map[string]any{}
	m["status"] = "running"     // want
	m["kind"] = "agent_handoff" // want
	m["status"] = models.ConversationStatusRunning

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
	_ = v == models.ConversationStatusRunning // want
	_ = models.ConversationStatusRunning != v // want
	switch v {
	case models.WorkspaceToolHandoff: // want
	case "x", models.WorkspaceToolCreate: // want
	}

	type value interface{ any }
	type status = models.ConversationStatus
	var wrapped value
	var typed status
	_ = typed == wrapped // want

	_ = v == string(models.ConversationStatusRunning)
	_ = v == "x"
	_ = v == nil
	_ = v.(models.ConversationStatus) == models.ConversationStatusRunning
	switch v.(type) {
	case models.WorkspaceToolKind:
	}
	switch v {
	case string(models.WorkspaceToolHandoff):
	}
}
