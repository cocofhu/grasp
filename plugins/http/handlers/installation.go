package handlers

import (
	"errors"
	"net/http"

	"github.com/gin-gonic/gin"

	apperr "github.com/cocofhu/grasp/kernel/errors"
	agentcodes "github.com/cocofhu/grasp/plugins/agent/api/errcodes"
	credentialapi "github.com/cocofhu/grasp/plugins/agent/credentials/api"
	"github.com/cocofhu/grasp/plugins/agent/credentials/api/crypto"
	"github.com/cocofhu/grasp/plugins/code-hosting/api/gitref"
	identitycodes "github.com/cocofhu/grasp/plugins/identity/api/errcodes"
	auditapi "github.com/cocofhu/grasp/plugins/identity/audit/api"
	installationapi "github.com/cocofhu/grasp/plugins/identity/installation/api"
)

var errInstallationUnavailable = apperr.New(http.StatusInternalServerError, identitycodes.InstallationUnavailable, "installation unavailable", nil)

var errCredentialUnavailable = apperr.New(http.StatusNotFound, agentcodes.CredentialUnavailable, "credentials unavailable", nil)

func (h *Handlers) GetInstallation(c *gin.Context) {
	if h.Installation == nil {
		writeError(c, errInstallationUnavailable)
		return
	}
	p, err := h.Installation.Installation()
	if err != nil {
		writeInstallationErr(c, err)
		return
	}
	c.JSON(http.StatusOK, installationDTO(p, h.Installation.TokenBreakdown()))
}

func (h *Handlers) UpdateInstallation(c *gin.Context) {
	if h.Installation == nil {
		writeError(c, errInstallationUnavailable)
		return
	}
	var b installationapi.InstallationPatch
	if err := c.ShouldBindJSON(&b); err != nil {
		writeError(c, errInvalidRequestBody)
		return
	}
	p, err := h.Installation.Update(b)
	if err != nil {
		writeInstallationErr(c, err)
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
		Action:       auditapi.AuditActionInstallationConfig,
		ResourceType: "installation",
		Outcome:      string(auditapi.AuditOutcomeOK),
		Summary:      "update installation config",
		Payload:      payload,
	})
	c.JSON(http.StatusOK, installationDTO(p, h.Installation.TokenBreakdown()))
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
	c.JSON(http.StatusOK, gin.H{"items": rows})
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
	h.recordAudit(auditapi.Record{Actor: h.auditActorFromContext(c), Action: auditapi.AuditActionInstallationConfig, ResourceType: "credential", ResourceID: v.ID, Outcome: string(auditapi.AuditOutcomeOK), Summary: "create credential", Payload: map[string]any{"type": v.Type, "provider": v.Provider, "name": v.Name}})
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
	h.recordAudit(auditapi.Record{Actor: h.auditActorFromContext(c), Action: auditapi.AuditActionInstallationConfig, ResourceType: "credential", ResourceID: v.ID, Outcome: string(auditapi.AuditOutcomeOK), Summary: "update credential", Payload: map[string]any{"type": v.Type, "provider": v.Provider, "name": v.Name, "cleared": b.Clear}})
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
	h.recordAudit(auditapi.Record{Actor: h.auditActorFromContext(c), Action: auditapi.AuditActionInstallationConfig, ResourceType: "credential", ResourceID: credentialID, Outcome: string(auditapi.AuditOutcomeOK), Summary: "revoke credential"})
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
	h.recordAudit(auditapi.Record{Actor: h.auditActorFromContext(c), Action: auditapi.AuditActionInstallationConfig, ResourceType: "credential", ResourceID: credentialID, Outcome: string(auditapi.AuditOutcomeOK), Summary: "clear credential"})
	c.JSON(http.StatusOK, gin.H{"status": apiStatusCleared})
}

const credentialRemoved = "removed"

// RemoveCredential deletes a installation credential row of any kind. It does not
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
	h.recordAudit(auditapi.Record{Actor: h.auditActorFromContext(c), Action: auditapi.AuditActionInstallationConfig, ResourceType: "credential", ResourceID: credentialID, Outcome: string(auditapi.AuditOutcomeOK), Summary: "remove credential"})
	c.JSON(http.StatusOK, gin.H{"status": credentialRemoved})
}

func isSecretsKeyErr(err error) bool {
	return errors.Is(err, crypto.ErrNoSecretsKey) || errors.Is(err, crypto.ErrInvalidSecretsKey)
}

func writeSecretsKeyErr(c *gin.Context, err error) {
	writeError(c, apperr.Wrap(err, http.StatusPreconditionFailed, agentcodes.SecretsKeyMissing, "server secrets key is missing or invalid", nil))
}

func writeCredentialErr(c *gin.Context, err error) {
	switch {
	case errors.Is(err, credentialapi.ErrCredentialAliasTaken):
		alias := ""
		var taken *credentialapi.CredentialAliasTakenError
		if errors.As(err, &taken) {
			alias = taken.Alias
		}
		writeError(c, apperr.Wrap(err, http.StatusConflict, agentcodes.AliasTaken, err.Error(), map[string]any{"alias": alias}))
	case errors.Is(err, gitref.ErrGitCredentialHost), errors.Is(err, credentialapi.ErrCredentialPurpose), errors.Is(err, credentialapi.ErrCredentialKnownHosts), errors.Is(err, credentialapi.ErrCredentialType), errors.Is(err, credentialapi.ErrCredentialName), errors.Is(err, credentialapi.ErrCredentialTarget), errors.Is(err, credentialapi.ErrCredentialEnvKey):
		writeErrorStatus(c, http.StatusBadRequest, err)
	case errors.Is(err, credentialapi.ErrCredentialNotFound):
		writeErrorStatus(c, http.StatusNotFound, err)
	case isSecretsKeyErr(err):
		writeSecretsKeyErr(c, err)
	default:
		writeError(c, err)
	}
}

func writeInstallationErr(c *gin.Context, err error) {
	status := http.StatusInternalServerError
	if errors.Is(err, installationapi.ErrInstallationMissing) {
		status = http.StatusNotFound
	}
	writeErrorStatus(c, status, err)
}

func installationDTO(p installationapi.Profile, tokens installationapi.TokenBreakdown) installationapi.Details {
	return installationapi.Details{
		Name: p.Name, Description: p.Description, UnknownModelDisplayName: p.UnknownModelDisplayName,
		CreatedAt: p.CreatedAt, UpdatedAt: p.UpdatedAt,
		TotalTokens: tokens.Total,
	}
}
