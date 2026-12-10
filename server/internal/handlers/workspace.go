package handlers

import (
	"context"
	"errors"
	"net/http"

	"github.com/cocofhu/grasp/internal/apperr"
	auditapi "github.com/cocofhu/grasp/internal/audit/api"
	credentialapi "github.com/cocofhu/grasp/internal/credential/api"
	"github.com/cocofhu/grasp/internal/crypto"
	"github.com/cocofhu/grasp/internal/models"
	workspaceapi "github.com/cocofhu/grasp/internal/workspace/api"

	"github.com/gin-gonic/gin"
)

var errWorkspaceUnavailable = apperr.New(http.StatusInternalServerError, apperr.WorkspaceUnavailable, "workspace unavailable", nil)

var errCredentialUnavailable = apperr.New(http.StatusNotFound, apperr.CredentialUnavailable, "credentials unavailable", nil)

func (h *Handlers) GetWorkspace(c *gin.Context) {
	if h.Workspace == nil {
		writeError(c, errWorkspaceUnavailable)
		return
	}
	p, err := h.Workspace.Workspace()
	if err != nil {
		writeWorkspaceErr(c, err)
		return
	}
	c.JSON(http.StatusOK, workspaceDTO(p, h.Workspace.WorkflowCount(), h.Workspace.TokenBreakdown()))
}

func (h *Handlers) ListRunTags(c *gin.Context) {
	if h.Runs == nil {
		writeError(c, apperr.New(http.StatusNotFound, apperr.RunTagsUnavailable, "Run tags are unavailable", nil))
		return
	}
	c.JSON(http.StatusOK, gin.H{"tags": h.Runs.RunTags()})
}

func (h *Handlers) UpdateWorkspace(c *gin.Context) {
	if h.Workspace == nil {
		writeError(c, errWorkspaceUnavailable)
		return
	}
	var b workspaceapi.WorkspacePatch
	if err := c.ShouldBindJSON(&b); err != nil {
		writeError(c, errInvalidRequestBody)
		return
	}
	p, err := h.Workspace.Update(b)
	if err != nil {
		writeWorkspaceErr(c, err)
		return
	}
	changed := []string{}
	if b.Name != nil {
		changed = append(changed, "name")
	}
	if b.Description != nil {
		changed = append(changed, "description")
	}
	if b.UnknownModelDisplayName != nil {
		changed = append(changed, "unknownModelDisplayName")
	}
	payload := map[string]any{"changed": changed, "name": p.Name}
	h.recordAudit(auditapi.Record{
		Actor:        h.auditActorFromContext(c),
		Action:       models.AuditActionWorkspaceConfig,
		ResourceType: "workspace",
		Outcome:      string(models.AuditOutcomeOK),
		Summary:      "update workspace config",
		Payload:      payload,
	})
	c.JSON(http.StatusOK, workspaceDTO(p, h.Workspace.WorkflowCount(), h.Workspace.TokenBreakdown()))
}

// ListCredentials returns metadata and masked values only.
func (h *Handlers) ListCredentials(c *gin.Context) {
	if h.Credentials == nil {
		writeError(c, errCredentialUnavailable)
		return
	}
	rows, err := h.Credentials.List()
	if err != nil {
		writeCredentialErr(c, err)
		return
	}
	rows = append(rows, h.credentialAdapters(c.Request.Context())...)
	c.JSON(http.StatusOK, gin.H{"items": rows})
}

// credentialAdapters exposes credentials that already have a dedicated
// encrypted/hash-backed service. The adapter only returns metadata and a
// masked prefix; it never copies plaintext into Credential storage.
func (h *Handlers) credentialAdapters(ctx context.Context) []credentialapi.CredentialView {
	out := make([]credentialapi.CredentialView, 0)
	if h.APIKeys != nil && h.WF != nil {
		for _, wf := range h.WF.List() {
			for _, key := range h.APIKeys.List(ctx, wf.ID) {
				out = append(out, credentialapi.CredentialView{
					ID: "workflow:" + key.ID, Type: string(models.CredentialTypeWorkflow),
					Name: key.Name, Target: wf.ID, TargetType: "workflow", TargetID: wf.ID,
					Masked: key.KeyPrefix, Source: string(credentialapi.CredentialViewSourceWorkflow), Configured: true, Enabled: key.RevokedAt == nil,
					RevokedAt: key.RevokedAt, CreatedAt: key.CreatedAt,
				})
			}
		}
	}
	return out
}

func (h *Handlers) CreateCredential(c *gin.Context) {
	if h.Credentials == nil {
		writeError(c, errCredentialUnavailable)
		return
	}
	var b credentialapi.CredentialInput
	if err := c.ShouldBindJSON(&b); err != nil {
		writeError(c, errInvalidRequestBody)
		return
	}
	v, err := h.Credentials.Create(b)
	if err != nil {
		writeCredentialErr(c, err)
		return
	}
	h.recordAudit(auditapi.Record{Actor: h.auditActorFromContext(c), Action: models.AuditActionWorkspaceConfig, ResourceType: "credential", ResourceID: v.ID, Outcome: string(models.AuditOutcomeOK), Summary: "create credential", Payload: map[string]any{"type": v.Type, "provider": v.Provider, "name": v.Name}})
	c.JSON(http.StatusOK, v)
}

func (h *Handlers) UpdateCredential(c *gin.Context) {
	if h.Credentials == nil {
		writeError(c, errCredentialUnavailable)
		return
	}
	var b credentialapi.CredentialInput
	if err := c.ShouldBindJSON(&b); err != nil {
		writeError(c, errInvalidRequestBody)
		return
	}
	v, err := h.Credentials.Update(c.Param("credentialId"), b)
	if err != nil {
		writeCredentialErr(c, err)
		return
	}
	h.recordAudit(auditapi.Record{Actor: h.auditActorFromContext(c), Action: models.AuditActionWorkspaceConfig, ResourceType: "credential", ResourceID: v.ID, Outcome: string(models.AuditOutcomeOK), Summary: "update credential", Payload: map[string]any{"type": v.Type, "provider": v.Provider, "name": v.Name, "cleared": b.Clear}})
	c.JSON(http.StatusOK, v)
}

func (h *Handlers) RevokeCredential(c *gin.Context) {
	if h.Credentials == nil {
		writeError(c, errCredentialUnavailable)
		return
	}
	credentialID := c.Param("credentialId")
	if err := h.Credentials.Revoke(credentialID); err != nil {
		writeCredentialErr(c, err)
		return
	}
	h.recordAudit(auditapi.Record{Actor: h.auditActorFromContext(c), Action: models.AuditActionWorkspaceConfig, ResourceType: "credential", ResourceID: credentialID, Outcome: string(models.AuditOutcomeOK), Summary: "revoke credential"})
	c.JSON(http.StatusOK, gin.H{"status": apiStatusRevoked})
}

func (h *Handlers) ClearCredential(c *gin.Context) {
	if h.Credentials == nil {
		writeError(c, errCredentialUnavailable)
		return
	}
	credentialID := c.Param("credentialId")
	if _, err := h.Credentials.Get(credentialID); err != nil {
		writeCredentialErr(c, err)
		return
	}
	if err := h.Credentials.Clear(credentialID); err != nil {
		writeCredentialErr(c, err)
		return
	}
	h.recordAudit(auditapi.Record{Actor: h.auditActorFromContext(c), Action: models.AuditActionWorkspaceConfig, ResourceType: "credential", ResourceID: credentialID, Outcome: string(models.AuditOutcomeOK), Summary: "clear credential"})
	c.JSON(http.StatusOK, gin.H{"status": apiStatusCleared})
}

const credentialRemoved = "removed"

// RemoveCredential deletes a workspace credential row of any kind. It does not
// replace ClearCredential: DELETE without the /account suffix still only wipes the secret.
func (h *Handlers) RemoveCredential(c *gin.Context) {
	if h.Credentials == nil {
		writeError(c, errCredentialUnavailable)
		return
	}
	credentialID := c.Param("credentialId")
	if _, err := h.Credentials.Get(credentialID); err != nil {
		writeCredentialErr(c, err)
		return
	}
	if err := h.Credentials.Remove(credentialID); err != nil {
		writeCredentialErr(c, err)
		return
	}
	h.recordAudit(auditapi.Record{Actor: h.auditActorFromContext(c), Action: models.AuditActionWorkspaceConfig, ResourceType: "credential", ResourceID: credentialID, Outcome: string(models.AuditOutcomeOK), Summary: "remove credential"})
	c.JSON(http.StatusOK, gin.H{"status": credentialRemoved})
}

func isSecretsKeyErr(err error) bool {
	return errors.Is(err, crypto.ErrNoSecretsKey) || errors.Is(err, crypto.ErrInvalidSecretsKey)
}

func writeSecretsKeyErr(c *gin.Context, err error) {
	writeError(c, apperr.Wrap(err, http.StatusPreconditionFailed, apperr.SecretsKeyMissing, "server secrets key is missing or invalid", nil))
}

func writeCredentialErr(c *gin.Context, err error) {
	switch {
	case errors.Is(err, credentialapi.ErrCredentialAliasTaken):
		alias := ""
		var taken *credentialapi.CredentialAliasTakenError
		if errors.As(err, &taken) {
			alias = taken.Alias
		}
		writeError(c, apperr.Wrap(err, http.StatusConflict, apperr.AliasTaken, err.Error(), map[string]any{"alias": alias}))
	case errors.Is(err, models.ErrGitCredentialHost), errors.Is(err, credentialapi.ErrCredentialPurpose), errors.Is(err, credentialapi.ErrCredentialKnownHosts), errors.Is(err, credentialapi.ErrCredentialType), errors.Is(err, credentialapi.ErrCredentialName), errors.Is(err, credentialapi.ErrCredentialTarget), errors.Is(err, credentialapi.ErrCredentialEnvKey):
		writeErrorStatus(c, http.StatusBadRequest, err)
	case errors.Is(err, credentialapi.ErrCredentialNotFound):
		writeErrorStatus(c, http.StatusNotFound, err)
	case isSecretsKeyErr(err):
		writeSecretsKeyErr(c, err)
	default:
		writeError(c, err)
	}
}

func writeWorkspaceErr(c *gin.Context, err error) {
	status := http.StatusInternalServerError
	if errors.Is(err, workspaceapi.ErrWorkspaceMissing) {
		status = http.StatusNotFound
	}
	writeErrorStatus(c, status, err)
}

func workspaceDTO(p workspaceapi.Profile, workflowCount int64, tokens workspaceapi.TokenBreakdown) workspaceapi.Details {
	return workspaceapi.Details{
		Name: p.Name, Description: p.Description, UnknownModelDisplayName: p.UnknownModelDisplayName,
		CreatedAt: p.CreatedAt, UpdatedAt: p.UpdatedAt,
		WorkflowCount: workflowCount, TotalTokens: tokens.Total, WorkflowTokens: tokens.Workflow,
	}
}
