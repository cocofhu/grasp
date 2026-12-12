package handlers

import (
	"net/http"

	"github.com/gin-gonic/gin"

	"github.com/cocofhu/grasp/internal/apperr"
	"github.com/cocofhu/grasp/internal/handlers/internal/workflowchat"
	"github.com/cocofhu/grasp/internal/models"
)

// WorkflowSoloAccess authorizes an authenticated request for a bound session.
func (h *Handlers) WorkflowSoloAccess(c *gin.Context) {
	h.authorizeWorkflowSession(c, c.Param("id"))
}

func (h *Handlers) authorizeWorkflowSession(c *gin.Context, id string) {
	if h.WorkflowSessionLink == nil {
		return
	}
	run, owner, err := h.WorkflowSessionLink(id)
	if err != nil {
		writeError(c, err)
		c.Abort()
		return
	}
	if run.ID == "" {
		return
	}
	if h.Auth != nil && sessionUsername(c) == "" {
		if _, ok := h.Auth.RequireSession(c); !ok {
			return
		}
	}
	actor, ok := h.sessionUser(c)
	if !ok {
		c.Abort()
		return
	}
	workflowchat.Check(c, run, owner, actor, h.isWorkflowAdmin(c, actor), writeError, h.recordAudit)
}

// WorkflowSandboxAccess protects browser entry points that can control a resident.
func (h *Handlers) WorkflowSandboxAccess(c *gin.Context) {
	if h.Sbx == nil || h.WorkflowSessionLink == nil {
		return
	}
	param := "id"
	if c.Param("sandboxId") != "" {
		param = "sandboxId"
	}
	if id, ok := parseUintParam(c, param); ok {
		if row, err := h.Sbx.ConnectionRecord(id); err == nil && row != nil && row.Solo && row.ThreadID != "" {
			h.authorizeWorkflowSession(c, row.ThreadID)
		}
	}
}

func sandboxSessionUsername(c *gin.Context) string {
	if access, ok := workflowchat.From(c); ok {
		return access.Owner
	}
	return sessionUsername(c)
}

func (h *Handlers) isWorkflowAdmin(c *gin.Context, actor string) bool {
	return h.Auth != nil && actor != "" && h.Auth.IsAdmin(c.Request.Context(), actor)
}

// WorkflowRunWriteAccess applies the same owner boundary to existing run commands.
func (h *Handlers) WorkflowRunWriteAccess(c *gin.Context) {
	h.authorizeWorkflowRunWrite(c, c.Param("id"))
}

func (h *Handlers) workflowArtifactWriteAccess(c *gin.Context) {
	if a, ok := h.Arts.GetByID(c.Request.Context(), c.Param("id")); ok {
		h.authorizeWorkflowRunWrite(c, a.RunID)
	}
}

func (h *Handlers) authorizeWorkflowRunWrite(c *gin.Context, runID string) {
	if h.Runs == nil || c.Request.Method == http.MethodGet {
		return
	}
	run, ok := h.Runs.Get(runID)
	if !ok {
		return
	}
	if run.ExecutionVersion != models.RunExecutionSession || run.SessionFlow == nil {
		writeError(c, apperr.New(http.StatusForbidden, apperr.AccessDenied, "historical runs are read-only", nil))
		c.Abort()
		return
	}
	actor, ok := h.sessionUser(c)
	if !ok {
		c.Abort()
		return
	}
	workflowchat.Check(c, run, run.SessionFlow.Owner, actor, h.isWorkflowAdmin(c, actor), writeError, h.recordAudit)
}

func (h *Handlers) soloSocketCancel(c *gin.Context, id, user string) func() {
	access, scoped := workflowchat.From(c)
	if scoped && !access.CanWrite {
		return nil
	}
	return func() {
		if err := h.cancelSoloSessionTurn(c, id, user); err == nil && scoped && access.Actor != access.Owner {
			h.recordAudit(access.Audit("cancel turn"))
		}
	}
}

func (h *Handlers) cancelSoloSessionTurn(c *gin.Context, id, user string) error {
	if access, ok := workflowchat.From(c); ok {
		return h.Eng.CancelClarifyTurn(access.Run.ID, access.Run.SessionFlow.NodeID)
	}
	return h.Solo.Cancel(id, user)
}

func (h *Handlers) workflowSoloTurn(c *gin.Context, access workflowchat.Access, body soloTurnRequest) {
	key := c.GetHeader("Idempotency-Key")
	if !validClientMessageID(key) {
		writeError(c, apperr.New(http.StatusBadRequest, apperr.ClientMessageIDInvalid, "clientMessageId must be a UUID", nil))
		return
	}
	var refs []models.MessageReference
	if len(body.References) != 0 {
		scope, err := h.Solo.SessionReferenceScope(access.Run.SessionID, access.Owner)
		if err != nil {
			writeError(c, err)
			return
		}
		refs, err = h.Solo.PrepareScopedReferences(c.Request.Context(), scope, body.References)
		if err != nil {
			writeError(c, err)
			return
		}
	}
	if err := h.Eng.Reply(access.Run.ID, access.Run.SessionFlow.NodeID,
		key, body.Text, body.Images, body.Annotations, refs, false, false); err != nil {
		writeErrorStatus(c, http.StatusBadRequest, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"waiting": 0})
}

func (h *Handlers) runDetailForCaller(c *gin.Context, run models.Run) gin.H {
	out := h.runDetailDTO(run)
	actor := sessionUsername(c)
	addRunSession(out, run, actor, h.isWorkflowAdmin(c, actor))
	return out
}

func addRunSession(out gin.H, run models.Run, actor string, admin bool) {
	if run.ExecutionVersion == models.RunExecutionSession && run.SessionFlow != nil {
		out["workflowSession"] = workflowchat.Summary(run, admin || (actor != "" && actor == run.SessionFlow.Owner))
	}
}
