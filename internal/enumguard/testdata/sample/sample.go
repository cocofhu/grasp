package sample

import (
	"fmt"
	"net/http"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"

	apperr "github.com/cocofhu/grasp/kernel/errors"
	"github.com/cocofhu/grasp/plugins/agent/api/grants"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/message"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/sessionstate"
	conversationschema "github.com/cocofhu/grasp/plugins/conversation/records/schema"
)

const raw = "starting"
const wrong sessionstate.Status = "running"      // want
const wrongState sessionstate.Status = "closing" // want

type runStatusAlias = sessionstate.Status

const reexported runStatusAlias = sessionstate.Running
const localAlias runStatusAlias = reexported
const wrongAlias runStatusAlias = "running" // want

func usesErrorCodes() {
	_ = apperr.New(400, "x_y", "m", nil) // want
	_ = apperr.New(400, apperr.RequestInvalid, "m", nil)
}

func usesEnums(chat conversationschema.Conversation, tool struct{ Kind grants.WorkspaceToolKind }, db *gorm.DB, n int) {
	_ = chat.Status == "running" // want
	switch chat.Status {
	case "error": // want
	}
	_ = sessionstate.Status("starting")                                             // want
	_ = sessionstate.Status("run" + "ning")                                         // want
	_ = chat.Status == raw                                                          // want
	_ = []message.ConversationMessageStatus{"running"}                              // want
	_ = tool.Kind == "agent_handoff"                                                // want
	db.Where("status = ?", "running")                                               // want
	db.Where("kind = ?", "agent_handoff")                                           // want
	db.Where("name = ? AND status NOT IN ?", "output", []string{"running"})         // want
	db.Where("note = '?' AND conversations.\"status\" = ?", "starting")             // want
	db.Where("status IN (?, ?)", sessionstate.Running, "error")                     // want
	db.First(&chat, "status = ?", "running")                                        // want
	db.Update("status", "running")                                                  // want
	_ = map[string]any{"status": "cancelled"}                                       // want
	_ = gin.H{"kind": "agent_handoff"}                                              // want
	_ = "SELECT * FROM conversations WHERE status = 'starting'"                     // want
	_ = "SELECT * FROM conversations WHERE \"status\" NOT IN ('starting', 'error')" // want

	var sb struct{ Status string }
	const sandboxRunning = "running"
	_ = sb.Status == sandboxRunning
	_ = chat.Status == sessionstate.Running
	db.Where("title = ?", "chat")
	db.Where("name = ?", "output")
	db.Where("status = ?", sessionstate.Starting)
	db.Where("status = ?", string(sessionstate.Starting))
	db.Where("status NOT IN ?", []sessionstate.Status{sessionstate.Running, sessionstate.Closed})
	_ = map[string]any{"type": "agent_handoff"}
	_ = gin.H{"kind": grants.WorkspaceToolHandoff}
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
	type runStatus = sessionstate.Status
	var status runStatus = sessionstate.Running
	_ = (row.Status) == string(status) // want
	_ = string(status) != ptr.Status   // want
	switch row.Status {
	case string(sessionstate.Running), // want
		string(sessionstate.Error): // want
	}
	type promoted struct{ *sampleRow }
	var embedded promoted
	_ = embedded.Status == string(sessionstate.Running) // want
	var anonymous struct{ Status string }
	_ = anonymous.Status == string(sessionstate.Running) // want
	type plain = string
	_ = row.Status == plain(sessionstate.Running) // want

	_ = local == string(sessionstate.Running)
	_ = chat.Status == sessionstate.Running
	_ = request.Method == string(sessionstate.Running)
	type distinct string
	var other struct{ Status distinct }
	_ = string(other.Status) == string(sessionstate.Running)
}

func comparesStringFunction(row sampleRow) {
	string := func(status sessionstate.Status) string { return fmt.Sprint(status) }
	_ = row.Status == string(sessionstate.Running)
}

func usesBareLiterals(s string, row sampleRow) {
	m := map[string]any{}
	m["status"] = "running"     // want
	m["kind"] = "agent_handoff" // want
	m["status"] = sessionstate.Running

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
	_ = v == sessionstate.Running // want
	_ = sessionstate.Running != v // want
	switch v {
	case grants.WorkspaceToolHandoff: // want
	case "x", grants.WorkspaceToolCreate: // want
	}

	type value interface{ any }
	type status = sessionstate.Status
	var wrapped value
	var typed status
	_ = typed == wrapped // want

	_ = v == string(sessionstate.Running)
	_ = v == "x"
	_ = v == nil
	_ = v.(sessionstate.Status) == sessionstate.Running
	switch v.(type) {
	case grants.WorkspaceToolKind:
	}
	switch v {
	case string(grants.WorkspaceToolHandoff):
	}
}
