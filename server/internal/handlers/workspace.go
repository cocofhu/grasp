package handlers

import (
	"errors"
	"net/http"

	"github.com/cocofhu/grasp/internal/apperr"
	"github.com/cocofhu/grasp/internal/auth"
	"github.com/cocofhu/grasp/internal/crypto"
	"github.com/cocofhu/grasp/internal/models"
	"github.com/cocofhu/grasp/internal/prompts"
	"github.com/cocofhu/grasp/internal/services"

	"github.com/gin-gonic/gin"
)

var errCredentialUnavailable = apperr.New(http.StatusNotFound, apperr.CredentialUnavailable, "credentials unavailable", nil)

type workspaceUpdateBody struct {
	Name                    *string `json:"name"`
	Description             *string `json:"description"`
	UnknownModelDisplayName *string `json:"unknownModelDisplayName"`
}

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
	var b workspaceUpdateBody
	if err := c.ShouldBindJSON(&b); err != nil {
		writeError(c, errInvalidRequestBody)
		return
	}
	p, err := h.Workspace.Update(b.Name, b.Description, b.UnknownModelDisplayName)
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
	h.recordAudit(services.AuditRecord{
		Actor:        h.auditActorFromContext(c),
		Action:       models.AuditActionWorkspaceConfig,
		ResourceType: "workspace",
		Outcome:      models.AuditOutcomeOK,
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
	rows, err := h.Credentials.List(h.credentialViewer(c))
	if err != nil {
		writeCredentialErr(c, err)
		return
	}
	rows = append(rows, h.credentialAdapters()...)
	c.JSON(http.StatusOK, gin.H{"items": rows})
}

// credentialAdapters exposes credentials that already have a dedicated
// encrypted/hash-backed service. The adapter only returns metadata and a
// masked prefix; it never copies plaintext into Credential storage.
func (h *Handlers) credentialAdapters() []services.CredentialView {
	out := make([]services.CredentialView, 0)
	if h.APIKeys != nil && h.WF != nil {
		for _, wf := range h.WF.List() {
			for _, key := range h.APIKeys.List(wf.ID) {
				out = append(out, services.CredentialView{
					ID: "workflow:" + key.ID, Type: "workflow",
					Name: key.Name, Target: wf.ID, TargetType: "workflow", TargetID: wf.ID,
					Masked: key.KeyPrefix, Source: "workflow", Configured: true, Enabled: key.RevokedAt == nil,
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
	var b services.CredentialInput
	if err := c.ShouldBindJSON(&b); err != nil {
		writeError(c, errInvalidRequestBody)
		return
	}
	b.Owner = h.credentialViewer(c)
	v, err := h.Credentials.Create(b)
	if err != nil {
		writeCredentialErr(c, err)
		return
	}
	h.recordAudit(services.AuditRecord{Actor: h.auditActorFromContext(c), Action: models.AuditActionWorkspaceConfig, ResourceType: "credential", ResourceID: v.ID, Outcome: models.AuditOutcomeOK, Summary: "create credential", Payload: map[string]any{"type": v.Type, "provider": v.Provider, "name": v.Name}})
	c.JSON(http.StatusOK, v)
}

func (h *Handlers) UpdateCredential(c *gin.Context) {
	if h.Credentials == nil {
		writeError(c, errCredentialUnavailable)
		return
	}
	var b services.CredentialInput
	if err := c.ShouldBindJSON(&b); err != nil {
		writeError(c, errInvalidRequestBody)
		return
	}
	b.Owner = h.credentialViewer(c)
	v, err := h.Credentials.Update(c.Param("credentialId"), b)
	if err != nil {
		writeCredentialErr(c, err)
		return
	}
	h.recordAudit(services.AuditRecord{Actor: h.auditActorFromContext(c), Action: models.AuditActionWorkspaceConfig, ResourceType: "credential", ResourceID: v.ID, Outcome: models.AuditOutcomeOK, Summary: "update credential", Payload: map[string]any{"type": v.Type, "provider": v.Provider, "name": v.Name, "cleared": b.Clear}})
	c.JSON(http.StatusOK, v)
}

func (h *Handlers) RevokeCredential(c *gin.Context) {
	if h.Credentials == nil {
		writeError(c, errCredentialUnavailable)
		return
	}
	credentialID := c.Param("credentialId")
	if _, err := h.Credentials.GetFor(credentialID, h.credentialViewer(c)); err != nil {
		writeCredentialErr(c, err)
		return
	}
	if err := h.Credentials.Revoke(credentialID); err != nil {
		writeCredentialErr(c, err)
		return
	}
	h.recordAudit(services.AuditRecord{Actor: h.auditActorFromContext(c), Action: models.AuditActionWorkspaceConfig, ResourceType: "credential", ResourceID: credentialID, Outcome: models.AuditOutcomeOK, Summary: "revoke credential"})
	c.JSON(http.StatusOK, gin.H{"status": "revoked"})
}

func (h *Handlers) ClearCredential(c *gin.Context) {
	if h.Credentials == nil {
		writeError(c, errCredentialUnavailable)
		return
	}
	credentialID := c.Param("credentialId")
	if _, err := h.Credentials.GetFor(credentialID, h.credentialViewer(c)); err != nil {
		writeCredentialErr(c, err)
		return
	}
	if err := h.Credentials.Clear(credentialID); err != nil {
		writeCredentialErr(c, err)
		return
	}
	h.recordAudit(services.AuditRecord{Actor: h.auditActorFromContext(c), Action: models.AuditActionWorkspaceConfig, ResourceType: "credential", ResourceID: credentialID, Outcome: models.AuditOutcomeOK, Summary: "clear credential"})
	c.JSON(http.StatusOK, gin.H{"status": "cleared"})
}

// RemoveCredential deletes a workspace credential row of any kind. It does not
// replace ClearCredential: DELETE without the /account suffix still only wipes the secret.
func (h *Handlers) RemoveCredential(c *gin.Context) {
	if h.Credentials == nil {
		writeError(c, errCredentialUnavailable)
		return
	}
	credentialID := c.Param("credentialId")
	if _, err := h.Credentials.GetFor(credentialID, h.credentialViewer(c)); err != nil {
		writeCredentialErr(c, err)
		return
	}
	if err := h.Credentials.Remove(credentialID); err != nil {
		writeCredentialErr(c, err)
		return
	}
	h.recordAudit(services.AuditRecord{Actor: h.auditActorFromContext(c), Action: models.AuditActionWorkspaceConfig, ResourceType: "credential", ResourceID: credentialID, Outcome: models.AuditOutcomeOK, Summary: "remove credential"})
	c.JSON(http.StatusOK, gin.H{"status": "removed"})
}

// ListCredentialUses handles GET /api/workspace/credentials/:credentialId/uses:
// the latest Agent uses of an Agent credential.
func (h *Handlers) ListCredentialUses(c *gin.Context) {
	if h.Credentials == nil {
		writeError(c, errCredentialUnavailable)
		return
	}
	uses, err := h.Credentials.AgentCredentialUses(c.Param("credentialId"), h.credentialViewer(c), 20, h.canViewAudit(c))
	if err != nil {
		writeCredentialErr(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"items": uses})
}

// credentialViewer is the signed-in user personal Agent credentials belong
// to. Without auth every request is the same "anonymous" user.
func (h *Handlers) credentialViewer(c *gin.Context) string {
	if h.Auth == nil {
		return "anonymous"
	}
	if sess, ok := auth.GetSession(c); ok {
		return sess.Username
	}
	return ""
}

// SecretsKeyMissingCode tells the UI to show a plain "server has no encryption
// key" message instead of the operator-facing error text.
const SecretsKeyMissingCode = "secrets_key_missing"

func isSecretsKeyErr(err error) bool {
	return errors.Is(err, crypto.ErrNoSecretsKey) || errors.Is(err, crypto.ErrInvalidSecretsKey)
}

func writeSecretsKeyErr(c *gin.Context, err error) {
	c.JSON(http.StatusPreconditionFailed, gin.H{"error": err.Error(), "code": SecretsKeyMissingCode})
}

func writeCredentialErr(c *gin.Context, err error) {
	var field *services.AgentCredentialFieldError
	switch {
	case errors.Is(err, services.ErrCredentialAliasTaken):
		alias := ""
		var taken *services.CredentialAliasTakenError
		if errors.As(err, &taken) {
			alias = taken.Alias
		}
		c.JSON(http.StatusConflict, gin.H{"error": err.Error(), "code": "alias_taken", "alias": alias})
	case errors.As(err, &field):
		params := map[string]any{"field": field.Field, "detail": prompts.NewError(field.Reason, nil)}
		failure := apperr.Wrap(err, http.StatusBadRequest, apperr.AgentCredentialInvalid, field.Error(), params)
		writeCodedError(c, failure, gin.H{"field": field.Field})
	case errors.Is(err, models.ErrGitCredentialHost), errors.Is(err, services.ErrCredentialPurpose), errors.Is(err, services.ErrCredentialKnownHosts), errors.Is(err, services.ErrCredentialType), errors.Is(err, services.ErrCredentialName), errors.Is(err, services.ErrCredentialTarget), errors.Is(err, services.ErrCredentialEnvKey):
		writeErrorStatus(c, http.StatusBadRequest, err)
	case errors.Is(err, services.ErrCredentialNotFound):
		writeErrorStatus(c, http.StatusNotFound, err)
	case isSecretsKeyErr(err):
		writeSecretsKeyErr(c, err)
	default:
		writeError(c, err)
	}
}

func writeWorkspaceErr(c *gin.Context, err error) {
	status := http.StatusInternalServerError
	if errors.Is(err, services.ErrWorkspaceMissing) {
		status = http.StatusNotFound
	}
	writeErrorStatus(c, status, err)
}
