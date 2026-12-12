package handlers

import (
	"encoding/json"
	"errors"
	"net/http"
	"strings"

	"github.com/cocofhu/grasp/internal/agentcatalog"
	agentapi "github.com/cocofhu/grasp/internal/agentcatalog/api"

	"github.com/cocofhu/grasp/internal/apperr"
	"github.com/cocofhu/grasp/internal/envauth"
	"github.com/cocofhu/grasp/internal/modelrouting"
	"github.com/cocofhu/grasp/internal/models"
	"github.com/gin-gonic/gin"
)

func (h *Handlers) ListAgents(c *gin.Context) {
	c.JSON(http.StatusOK, h.Agents.List())
}

func (h *Handlers) GetAgent(c *gin.Context) {
	a, ok := h.Agents.Get(c.Param("name"))
	if !ok {
		writeError(c, apperr.New(http.StatusNotFound, apperr.AgentNotFound, "agent not found", map[string]any{"agent": c.Param("name")}))
		return
	}
	c.JSON(http.StatusOK, a)
}

type agentBody struct {
	InheritModel       bool                      `json:"inheritModel"`
	ModelBinding       *modelrouting.Binding     `json:"modelBinding"`
	Name               string                    `json:"name"`
	CredentialBindings map[string]*string        `json:"credentialBindings,omitempty"`
	TemplateID         string                    `json:"templateId"`
	AcpBackend         string                    `json:"acpBackend"`
	Language           string                    `json:"language,omitempty"`
	Files              []agentapi.AgentFile      `json:"files"`
	MCP                []agentapi.MCPServer      `json:"mcp"`
	Env                map[string]string         `json:"env"`
	Layout             agentapi.AgentLayout      `json:"layout"`
	Capabilities       *models.AgentCapabilities `json:"capabilities"`
	Icon               *agentapi.AgentIcon       `json:"icon,omitempty"`
	Reason             string                    `json:"reason,omitempty"`
}

func (b *agentBody) UnmarshalJSON(data []byte) error {
	if err := agentcatalog.RejectEmojiIdentity(data); err != nil {
		return err
	}
	if err := agentcatalog.RejectUnknownIconFields(data); err != nil {
		return err
	}
	type plain agentBody
	next := plain{InheritModel: true}
	if err := json.Unmarshal(data, &next); err != nil {
		return err
	}
	if err := agentcatalog.ValidateAgentIcon(next.Icon); err != nil {
		return err
	}
	*b = agentBody(next)
	return nil
}

func (b agentBody) toAgent(name string) agentapi.Agent {
	return agentapi.Agent{
		InheritModel: b.InheritModel,
		Name:         name, CredentialBindings: b.CredentialBindings, AcpBackend: modelrouting.Backend(b.AcpBackend), ModelBinding: b.ModelBinding, Language: b.Language,
		Files: b.Files, MCP: b.MCP, Env: b.Env, Layout: b.Layout, Capabilities: b.Capabilities,
		Icon: b.Icon,
	}
}

// agentSaveStatus maps Agent save errors to HTTP status.
func agentSaveStatus(err error) int {
	if errors.Is(err, agentcatalog.ErrInvalidAcpBackend) || errors.Is(err, agentcatalog.ErrInvalidAgent) {
		return http.StatusBadRequest
	}
	return http.StatusInternalServerError
}

// CreateAgent registers a new user-defined Agent.
// Optional templateId copies an embedded role pack workspace (name stays client-supplied).
func (h *Handlers) CreateAgent(c *gin.Context) {
	var b agentBody
	if err := c.ShouldBindJSON(&b); err != nil {
		writeError(c, errInvalidRequestBody)
		return
	}
	name, err := agentcatalog.NormalizeAndValidateAgentName(b.Name)
	if err != nil {
		writeErrorStatus(c, http.StatusBadRequest, err)
		return
	}
	if h.Agents.Exists(name) {
		writeError(c, apperr.New(http.StatusConflict, apperr.AgentNameTaken, "agent already exists", nil))
		return
	}
	agent := b.toAgent(name)
	templateID := strings.TrimSpace(b.TemplateID)
	if templateID != "" {
		if err := agentcatalog.ApplyCreateTemplate(templateID, &agent); err != nil {
			writeErrorStatus(c, http.StatusBadRequest, err)
			return
		}
	}

	if len(agent.MCP) == 0 {
		agent.MCP = agentcatalog.DefaultPlatformMCP()
	}
	if err := h.Agents.Save(agent); err != nil {
		writeErrorStatus(c, agentSaveStatus(err), err)
		return
	}
	a, _ := h.Agents.Get(name)
	c.JSON(http.StatusCreated, a)
}

func (h *Handlers) SaveAgent(c *gin.Context) {
	var b agentBody
	if err := c.ShouldBindJSON(&b); err != nil {
		writeError(c, errInvalidRequestBody)
		return
	}
	name := c.Param("name")
	agent := b.toAgent(name)
	if err := envauth.RejectSecretEnvKeys(agent.Env); err != nil {
		writeError(c, err)
		return
	}
	if _, err := h.AgentWorkspace.SaveAgentWithVcs(agent, sessionUsername(c), strings.TrimSpace(b.Reason), true); err != nil {
		writeErrorStatus(c, agentSaveStatus(err), err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"status": "saved", "language": agent.Language})
}

func (h *Handlers) DeleteAgent(c *gin.Context) {
	name := c.Param("name")
	if agentcatalog.IsProtectedOnboardingAgentName(name) {
		writeError(c, agentcatalog.ErrProtectedOnboardingAgent)
		return
	}
	if err := h.Agents.Delete(name); err != nil {
		writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"status": deletionResultDeleted})
}

// renameAgentResp is the RenameAgent success payload: agent fields plus the
// count of WorkflowDef rows whose Def and/or Version graphs were rewritten.
type renameAgentResp struct {
	agentapi.Agent
	UpdatedWorkflowCount int `json:"updatedWorkflowCount"`
}

// RenameAgent atomically renames an existing Agent to the name in the body.
func (h *Handlers) RenameAgent(c *gin.Context) {
	old := c.Param("name")
	var b struct {
		Name string `json:"name"`
	}
	if err := c.ShouldBindJSON(&b); err != nil {
		writeError(c, errInvalidRequestBody)
		return
	}
	if agentcatalog.IsProtectedOnboardingAgentName(old) || agentcatalog.IsProtectedOnboardingAgentName(b.Name) {
		writeError(c, agentcatalog.ErrProtectedOnboardingAgent)
		return
	}
	name, err := agentcatalog.NormalizeAndValidateAgentName(b.Name)
	if err != nil {
		writeErrorStatus(c, http.StatusBadRequest, err)
		return
	}
	if agentcatalog.IsProtectedOnboardingAgentName(name) {
		writeError(c, agentcatalog.ErrProtectedOnboardingAgent)
		return
	}
	if !h.Agents.Exists(old) {
		writeError(c, apperr.New(http.StatusNotFound, apperr.AgentNotFound, "agent not found", map[string]any{"agent": c.Param("name")}))
		return
	}
	if name != old && h.Agents.Exists(name) {
		writeError(c, apperr.New(http.StatusConflict, apperr.AgentNameTaken, "agent already exists", nil))
		return
	}
	if err := h.Agents.Rename(old, name); err != nil {
		writeError(c, err)
		return
	}
	updatedWorkflowCount := 0
	if h.WF != nil && name != old {
		n, err := h.WorkflowEdit.RenameAgentProfileRefs(old, name)
		if err != nil {

			if rbErr := h.Agents.Rename(name, old); rbErr != nil {
				_ = c.Error(err)
				_ = c.Error(rbErr)
				writeError(c, apperr.New(http.StatusInternalServerError, apperr.AgentRenameRollbackFailed, "agent rename rollback failed", nil))
				return
			}
			_ = c.Error(err)
			writeError(c, apperr.Wrap(err, http.StatusInternalServerError, apperr.WorkflowReferenceRenameFailed, "rename workflow references: "+err.Error(), map[string]any{"detail": err.Error()}))
			return
		}
		updatedWorkflowCount = n
	}
	a, _ := h.Agents.Get(name)
	c.JSON(http.StatusOK, renameAgentResp{Agent: a, UpdatedWorkflowCount: updatedWorkflowCount})
}

// ExportAgent streams a ZIP export of one agent (on-disk state only).
func (h *Handlers) ExportAgent(c *gin.Context) {
	name := c.Param("name")
	raw, err := h.AgentWorkspace.ExportZIP(name)
	if err != nil {
		if strings.Contains(err.Error(), "not found") {
			writeError(c, apperr.New(http.StatusNotFound, apperr.AgentNotFound, "agent not found", map[string]any{"agent": c.Param("name")}))
			return
		}
		writeError(c, err)
		return
	}
	c.Header("Content-Type", "application/zip")
	c.Header("Content-Disposition", "attachment; filename="+name+".zip")
	c.Data(http.StatusOK, "application/zip", raw)
}

// ImportAgent accepts a multipart ZIP and creates or overwrites an agent.
func (h *Handlers) ImportAgent(c *gin.Context) {
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, agentcatalog.AgentZIPMaxRequestBytes)
	file, err := c.FormFile("file")
	if err != nil {
		var tooLarge *http.MaxBytesError
		if errors.As(err, &tooLarge) {
			writeError(c, agentcatalog.ErrAgentZIPBudget)
			return
		}
		writeError(c, apperr.New(http.StatusBadRequest, apperr.UploadFileRequired, "file is required", nil))
		return
	}
	targetName := strings.TrimSpace(c.PostForm("targetName"))
	if targetName == "" {
		writeError(c, apperr.New(http.StatusBadRequest, apperr.AgentTargetNameRequired, "targetName is required", nil))
		return
	}
	mode := agentapi.ImportZIPMode(strings.TrimSpace(c.PostForm("mode")))
	if mode == "" {
		mode = agentapi.ImportZIPCreate
	}

	if mode == agentapi.ImportZIPCreate {
		normalized, err := agentcatalog.NormalizeAndValidateAgentName(targetName)
		if err != nil {
			writeErrorStatus(c, http.StatusBadRequest, err)
			return
		}
		targetName = normalized
	}

	f, err := file.Open()
	if err != nil {
		writeErrorStatus(c, http.StatusBadRequest, err)
		return
	}
	defer func() { _ = f.Close() }()
	agent, err := h.AgentWorkspace.ImportZIPReader(f, file.Size, targetName, mode)
	if err != nil {
		writeErrorStatus(c, http.StatusBadRequest, err)
		return
	}
	c.JSON(http.StatusOK, agent)
}
