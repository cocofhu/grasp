package handlers

import (
	"errors"
	"io"
	"net/http"

	"github.com/cocofhu/grasp/internal/apperr"
	"github.com/cocofhu/grasp/internal/audit"
	auditapi "github.com/cocofhu/grasp/internal/audit/api"
	"github.com/cocofhu/grasp/internal/identity/httpapi"
	"github.com/cocofhu/grasp/internal/identity/httpapi/apikey"
	"github.com/cocofhu/grasp/internal/models"

	"github.com/gin-gonic/gin"
)

var errAPIKeyRequired = apperr.New(http.StatusUnauthorized, apperr.APIKeyRequired, "unauthorized", nil)

// --- API Key management (/api/*, session auth) ------------------------------

func (h *Handlers) identityKeyHandlers() httpapi.KeyHandlers {
	return httpapi.KeyHandlers{
		WorkflowKeys: h.APIKeys,
		SSHKeys:      h.SSHKeys,
		WorkflowExists: func(id string) bool {
			_, found := h.WF.Get(id)
			return found
		},
		Username:           h.notificationUsername,
		WriteError:         writeError,
		WriteErrorStatus:   writeErrorStatus,
		MissingWorkflow:    errWorkflowNotFound,
		InvalidRequestBody: errInvalidRequestBody,
	}
}

func (h *Handlers) ListAPIKeys(c *gin.Context) {
	h.identityKeyHandlers().ListAPIKeys(c)
}

func (h *Handlers) CreateAPIKey(c *gin.Context) {
	h.identityKeyHandlers().CreateAPIKey(c)
}

func (h *Handlers) RevokeAPIKey(c *gin.Context) {
	h.identityKeyHandlers().RevokeAPIKey(c)
}

// --- /v1 external API (Bearer API Key auth) --------------------------------

type v1StartRunBody struct {
	Inputs  map[string]any    `json:"inputs"`
	Trigger string            `json:"trigger"` // optional; empty → api; must be manual|api
	Tags    []string          `json:"tags"`
	Env     []models.EnvEntry `json:"env"` // optional run-scoped sandbox env snapshot
}

func (h *Handlers) V1StartRun(c *gin.Context) {
	wfID, ok := apikey.WorkflowID(c)
	if !ok {
		writeError(c, errAPIKeyRequired)
		return
	}
	pathID := c.Param("id")
	if pathID != wfID {
		writeError(c, errWorkflowNotFound)
		return
	}
	var b v1StartRunBody
	if err := c.ShouldBindJSON(&b); err != nil && !errors.Is(err, io.EOF) {
		writeError(c, errInvalidRequestBody)
		return
	}
	tags, err := models.NormalizeRunTags(b.Tags)
	if err != nil {
		writeErrorStatus(c, http.StatusBadRequest, err)
		return
	}
	run, err := h.Eng.StartRunFromPublished(wfID, b.Inputs, b.Trigger, tags, b.Env, apikey.Creator(c))
	if err != nil {
		writeErrorStatus(c, http.StatusBadRequest, err)
		return
	}
	if h.WF != nil {
		if _, ok := h.WF.Get(wfID); ok {
			trigger := run.Trigger
			if trigger == "" {
				trigger = b.Trigger
			}
			payload := map[string]any{
				"workflowId": wfID,
				"trigger":    trigger,
				"source":     "v1_api",
				"runId":      run.ID,
			}
			if len(run.SandboxEnv) > 0 {
				payload["env"] = audit.MaskSandboxEnvForAudit(run.SandboxEnv)
			}
			h.recordAudit(auditapi.Record{
				Actor:        audit.SystemActor(), // V1 API Key path has no Session
				CallerKind:   string(models.CallerKindAPIKey),
				Action:       models.AuditActionRunStart,
				ResourceType: "run",
				ResourceID:   run.ID,
				RunID:        run.ID,
				Outcome:      string(models.AuditOutcomeOK),
				Summary:      "start run (v1 api)",
				Payload:      payload,
			})
		}
	}
	c.JSON(http.StatusOK, v1StartRunDTO(*run))
}

func (h *Handlers) V1GetRun(c *gin.Context) {
	wfID, ok := apikey.WorkflowID(c)
	if !ok {
		writeError(c, errAPIKeyRequired)
		return
	}
	run, ok := h.Runs.Get(c.Param("id"))
	if !ok || run.WorkflowID != wfID {
		writeError(c, errRunNotFound)
		return
	}
	nodeIDs := h.Runs.CurrentNodeIDs([]models.Run{run})
	var errMsg string
	if run.Status == models.RunStatusFailed {
		// Prefer the aggregated display reason (covers early-exit fallbacks
		// where StateRun.error was never written).
		errMsg = h.Runs.AggregateRunFailure(run.ID, "").DisplayReason()
	}
	c.JSON(http.StatusOK, v1RunDTO(run, nodeIDs[run.ID], errMsg))
}

func (h *Handlers) V1RunArtifacts(c *gin.Context) {
	wfID, ok := apikey.WorkflowID(c)
	if !ok {
		writeError(c, errAPIKeyRequired)
		return
	}
	runID := c.Param("id")
	run, ok := h.Runs.Get(runID)
	if !ok || run.WorkflowID != wfID {
		writeError(c, errRunNotFound)
		return
	}
	arts := h.Arts.ByRun(c.Request.Context(), runID)
	out := make([]gin.H, 0, len(arts))
	for _, a := range arts {
		out = append(out, v1ArtifactDTO(a))
	}
	c.JSON(http.StatusOK, out)
}

func (h *Handlers) V1DownloadArtifact(c *gin.Context) {
	wfID, ok := apikey.WorkflowID(c)
	if !ok {
		writeError(c, errAPIKeyRequired)
		return
	}
	a, ok := h.Arts.GetByID(c.Request.Context(), c.Param("id"))
	if !ok || a.WorkflowID != wfID {
		writeError(c, errArtifactRecordNotFound)
		return
	}
	h.serveArtifactFile(c, true)
}

func (h *Handlers) V1CancelRun(c *gin.Context) {
	wfID, ok := apikey.WorkflowID(c)
	if !ok {
		writeError(c, errAPIKeyRequired)
		return
	}
	runID := c.Param("id")
	run, ok := h.Runs.Get(runID)
	if !ok || run.WorkflowID != wfID {
		writeError(c, errRunNotFound)
		return
	}
	if run.ExecutionVersion != models.RunExecutionSession {
		writeError(c, apperr.New(http.StatusForbidden, apperr.AccessDenied, "historical runs are read-only", nil))
		return
	}
	if err := h.Eng.Cancel(runID); err != nil {
		writeErrorStatus(c, http.StatusBadRequest, err)
		return
	}
	h.recordAudit(auditapi.Record{
		Actor:        audit.SystemActor(), // V1 API Key path has no Session
		CallerKind:   string(models.CallerKindAPIKey),
		Action:       models.AuditActionRunCancel,
		ResourceType: "run",
		ResourceID:   runID,
		RunID:        runID,
		Outcome:      string(models.AuditOutcomeOK),
		Summary:      "cancel run (v1 api)",
		Payload:      map[string]any{"workflowId": run.WorkflowID, "source": "v1_api", "runId": runID},
	})
	c.JSON(http.StatusOK, gin.H{"status": models.RunStatusCancelled})
}
