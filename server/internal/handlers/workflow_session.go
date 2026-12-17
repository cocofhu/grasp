package handlers

import (
	"net/http"
	"strconv"

	"github.com/gin-gonic/gin"

	"github.com/cocofhu/grasp/internal/apperr"
	"github.com/cocofhu/grasp/internal/handlers/internal/workflowchat"
	"github.com/cocofhu/grasp/internal/models"
	"github.com/cocofhu/grasp/internal/prompts"
	soloflowapi "github.com/cocofhu/grasp/internal/soloflow/api"
	solosession "github.com/cocofhu/grasp/internal/soloflow/session"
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
	actor, ok := h.workflowSessionUser(c)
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
	actor, ok := h.sessionUser(c)
	if !ok {
		c.Abort()
		return
	}
	workflowchat.CheckRunWrite(c, run, actor, h.isWorkflowAdmin(c, actor), writeError, h.recordAudit)
}

func (h *Handlers) soloSocketCancel(c *gin.Context, id, user string) func(string) error {
	access, scoped := workflowchat.From(c)
	if scoped && !access.CanWrite {
		return nil
	}
	return func(turnID string) error {
		if !scoped {
			return h.Solo.Cancel(id, user)
		}
		// A connection spans multiple visits. Recheck the actor and binding on
		// each command, not just when upgrading the request.
		if h.Auth != nil {
			sess, err := h.Auth.SessionFromRequest(c)
			if err != nil || sess.Username != access.Actor {
				return errAuthenticationRequired
			}
		}
		run, owner, err := h.WorkflowSessionLink(id)
		if err != nil {
			return err
		}
		if run.ID != access.Run.ID || run.SessionID != id || run.SessionFlow == nil || owner != access.Owner || access.Actor != owner && !h.isWorkflowAdmin(c, access.Actor) {
			return prompts.NewError(prompts.SessionFlowVisitChanged, nil)
		}
		if err := h.stopWorkflowTurn(run, turnID); err != nil {
			return err
		}
		if access.Actor != owner {
			h.recordAudit(access.Audit("cancel turn"))
		}
		return nil
	}
}

func (h *Handlers) stopWorkflowTurn(run models.Run, turnID string) error {
	if turnID == "" {
		// Compatibility for clients predating targeted cancellation.
		return h.Eng.CancelClarifyTurn(run.ID, run.SessionFlow.NodeID)
	}
	return h.Eng.CancelSessionTurn(run.ID, run.SessionFlow.NodeID, run.SessionFlow.VisitID, turnID)
}

func checkWorkflowVisit(c *gin.Context, run models.Run) error {
	visit := c.GetHeader("X-Workflow-Visit")
	if run.SessionFlow == nil || visit != "" && visit != strconv.FormatUint(uint64(run.SessionFlow.VisitID), 10) {
		return prompts.NewError(prompts.SessionFlowVisitChanged, nil)
	}
	return nil
}

func (h *Handlers) cancelSoloSessionTurn(c *gin.Context, id, user string) error {
	if access, ok := workflowchat.From(c); ok {
		if err := checkWorkflowVisit(c, access.Run); err != nil {
			return err
		}
		return h.stopWorkflowTurn(access.Run, c.GetHeader("X-Workflow-Turn"))
	}
	return h.Solo.Cancel(id, user)
}

func (h *Handlers) workflowSoloTurn(c *gin.Context, access workflowchat.Access, body solosession.SoloTurnInput) {
	if err := checkWorkflowVisit(c, access.Run); err != nil {
		writeErrorStatus(c, http.StatusConflict, err)
		return
	}
	key := c.GetHeader("Idempotency-Key")
	if key == "" {
		key = body.ClientMessageID
	}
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
	if err := h.Eng.ReplyToVisit(access.Run.SessionFlow.VisitID, access.Run.ID, access.Run.SessionFlow.NodeID,
		key, body.Text, body.Images, body.Annotations, refs, false, false); err != nil {
		writeWorkflowReplyError(c, err)
		return
	}
	var receipt soloflowapi.TurnWaiting
	if key != "" {
		requestID := models.WorkflowReplyRequest(access.Run.SessionFlow.VisitID, key)
		receipt.UserMsgID = models.WorkflowDeliveryID(access.Run.ID, requestID)
		receipt.Admission = soloflowapi.AdmissionScheduler
	}
	c.JSON(http.StatusOK, receipt)
}

func (h *Handlers) runDetailForCaller(c *gin.Context, run models.Run) gin.H {
	out := h.runDetailDTO(run)
	actor := sessionUsername(c)
	workflowchat.AddSession(c.Request.Context(), out, run, actor, h.isWorkflowAdmin(c, actor), h.WorkflowTranscript)
	return out
}
