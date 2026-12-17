// Package workflowchat implements the HTTP access boundary for workflow sessions.
package workflowchat

import (
	"net/http"

	"github.com/gin-gonic/gin"

	"github.com/cocofhu/grasp/internal/apperr"
	auditapi "github.com/cocofhu/grasp/internal/audit/api"
	"github.com/cocofhu/grasp/internal/models"
	sandboxapi "github.com/cocofhu/grasp/internal/sandbox/api"
)

const accessKey = "workflow_session_access"

// Access is the per-request workflow session binding after authorization.
type Access struct {
	Run      models.Run
	Owner    string
	Actor    string
	CanWrite bool
}

func From(c *gin.Context) (Access, bool) {
	value, _ := c.Get(accessKey)
	access, ok := value.(Access)
	return access, ok
}

// Check limits member access to the status and transcript of a workflow session.
// The caller resolves the run from the session record and handles personal sessions separately.
func Check(c *gin.Context, run models.Run, owner, actor string, admin bool, fail func(*gin.Context, error), audit func(auditapi.Record)) {
	access := Access{Run: run, Owner: owner, Actor: actor, CanWrite: actor == owner || admin}
	if !access.CanWrite && !isViewerRoute(c) {
		fail(c, apperr.New(http.StatusForbidden, apperr.AccessDenied, "forbidden", nil))
		c.Abort()
		return
	}
	Bind(c, access)
	c.Next()
	AuditOverride(c, access, audit)
}

// CheckRunWrite keeps historical execution immutable while allowing an
// administrator to explicitly delete one archived run. Artifact writes and
// other DELETE routes must never inherit this permission.
func CheckRunWrite(c *gin.Context, run models.Run, actor string, admin bool, fail func(*gin.Context, error), audit func(auditapi.Record)) {
	if run.ExecutionVersion == models.RunExecutionSession && run.SessionFlow != nil {
		Check(c, run, run.SessionFlow.Owner, actor, admin, fail, audit)
		return
	}
	if run.ExecutionVersion == models.RunExecutionLegacy && admin && c.Request.Method == http.MethodDelete && c.FullPath() == "/api/runs/:id" {
		// Legacy runs have no verified session owner. The standard deletion
		// path checks terminal status, then Check records the admin action.
		Check(c, run, "", actor, admin, fail, audit)
		return
	}
	fail(c, apperr.New(http.StatusForbidden, apperr.AccessDenied, "historical runs are read-only", nil))
	c.Abort()
}

// Bind shares the authorized workflow context with the standard Solo handlers.
func Bind(c *gin.Context, access Access) {
	c.Set(accessKey, access)
}

func AuditOverride(c *gin.Context, access Access, audit func(auditapi.Record)) {
	if access.CanWrite && access.Actor != access.Owner && (c.Request.Method != http.MethodGet || sandboxControlRoute(c.FullPath())) && c.Writer.Status() < http.StatusBadRequest {
		audit(access.Audit(c.Request.Method + " " + c.FullPath()))
	}
}

// BindDrawer rechecks the actor and resolves the current run sandbox.
func BindDrawer(c *gin.Context, runID, actor string, find func(string) (models.Run, bool), isAdmin func(string) bool, binding func(string, string) (sandboxapi.PreviewBinding, bool)) (sandboxapi.PreviewBinding, string, bool) {
	run, found := find(runID)
	if !found || run.ExecutionVersion != models.RunExecutionSession || run.SessionFlow == nil {
		sb, ok := binding(runID, actor)
		return sb, actor, ok
	}
	owner := run.SessionFlow.Owner
	if actor != owner && !isAdmin(actor) {
		return sandboxapi.PreviewBinding{}, "", false
	}
	sb, ok := binding(runID, owner)
	if !ok || sb.ThreadID != run.SessionID {
		return sandboxapi.PreviewBinding{}, "", false
	}
	Bind(c, Access{Run: run, Owner: owner, Actor: actor, CanWrite: true})
	return sb, owner, true
}

func sandboxControlRoute(route string) bool {
	switch route {
	case "/api/sandboxes/:id/terminal", "/sandbox/:id/*path", "/sandbox-bridge/:id/*path", "/sandbox-vnc/:sandboxId/ws":
		return true
	default:
		return false
	}
}

func isViewerRoute(c *gin.Context) bool {
	if c.Request.Method != http.MethodGet {
		return false
	}
	switch c.FullPath() {
	case "/api/solo/sessions/:id", "/api/solo/sessions/:id/messages", "/api/solo/sessions/:id/chat", "/api/solo/sessions/:id/task-info":
		return true
	case "/api/sandboxes/:id", "/api/sandboxes/:id/log":
		return true
	default:
		return false
	}
}

// Audit attributes an administrator's operation to their own account.
func (a Access) Audit(operation string) auditapi.Record {
	return auditapi.Record{
		Actor: auditapi.Actor{Username: a.Actor}, Action: models.AuditActionRunSession,
		ResourceType: "run", ResourceID: a.Run.ID, RunID: a.Run.ID,
		Payload: map[string]any{"operation": operation, "sessionId": a.Run.SessionID},
	}
}
