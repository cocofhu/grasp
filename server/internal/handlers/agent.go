package handlers

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"

	"github.com/cocofhu/grasp/internal/apperr"
	"github.com/cocofhu/grasp/internal/modelrouting"
	"github.com/cocofhu/grasp/internal/models"
	"github.com/cocofhu/grasp/internal/services"
	"github.com/gin-gonic/gin"
)

func (h *Handlers) ListAgents(c *gin.Context) {
	c.JSON(http.StatusOK, h.Agents.List())
}

func (h *Handlers) GetAgent(c *gin.Context) {
	a, ok := h.Agents.Get(c.Param("name"))
	if !ok {
		c.JSON(http.StatusNotFound, gin.H{"error": "not found"})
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
	Files              []services.AgentFile      `json:"files"`
	MCP                []services.MCPServer      `json:"mcp"`
	Env                map[string]string         `json:"env"`
	Layout             services.AgentLayout      `json:"layout"`
	Capabilities       *models.AgentCapabilities `json:"capabilities"`
	Icon               *services.AgentIcon       `json:"icon,omitempty"`
	Reason             string                    `json:"reason,omitempty"`
}

func (b *agentBody) UnmarshalJSON(data []byte) error {
	if err := services.RejectEmojiIdentity(data); err != nil {
		return err
	}
	if err := services.RejectUnknownIconFields(data); err != nil {
		return err
	}
	type plain agentBody
	next := plain{InheritModel: true}
	if err := json.Unmarshal(data, &next); err != nil {
		return err
	}
	if err := services.ValidateAgentIcon(next.Icon); err != nil {
		return err
	}
	*b = agentBody(next)
	return nil
}

func (b agentBody) toAgent(name string) services.Agent {
	return services.Agent{
		InheritModel: b.InheritModel,
		Name:         name, CredentialBindings: b.CredentialBindings, AcpBackend: b.AcpBackend, ModelBinding: b.ModelBinding, Language: b.Language,
		Files: b.Files, MCP: b.MCP, Env: b.Env, Layout: b.Layout, Capabilities: b.Capabilities,
		Icon: b.Icon,
	}
}

// agentSaveStatus maps Agent save errors to HTTP status.
func agentSaveStatus(err error) int {
	if errors.Is(err, services.ErrSecretEnvKey) || errors.Is(err, services.ErrInvalidAcpBackend) ||
		errors.Is(err, services.ErrInvalidAgent) || errors.Is(err, services.ErrInvalidAgentLanguage) {
		return http.StatusBadRequest
	}
	return http.StatusInternalServerError
}

// CreateAgent registers a new user-defined Agent.
// Optional templateId copies an embedded role pack workspace (name stays client-supplied).
func (h *Handlers) CreateAgent(c *gin.Context) {
	var b agentBody
	if err := c.ShouldBindJSON(&b); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	name, err := services.NormalizeAndValidateAgentName(b.Name)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	if h.Agents.Exists(name) {
		c.JSON(http.StatusConflict, gin.H{"error": "agent already exists"})
		return
	}
	agent := b.toAgent(name)
	templateID := strings.TrimSpace(b.TemplateID)
	if templateID != "" {
		if err := services.ApplyCreateTemplate(templateID, &agent); err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
			return
		}
	}

	if len(agent.MCP) == 0 {
		agent.MCP = services.DefaultPlatformMCP()
	}
	if err := h.Agents.Save(agent); err != nil {
		_ = c.Error(err)
		c.JSON(agentSaveStatus(err), gin.H{"error": err.Error()})
		return
	}
	a, _ := h.Agents.Get(name)
	c.JSON(http.StatusCreated, a)
}

func (h *Handlers) SaveAgent(c *gin.Context) {
	var b agentBody
	if err := c.ShouldBindJSON(&b); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	name := c.Param("name")
	agent := b.toAgent(name)
	if err := services.RejectSecretEnvKeys(agent.Env); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	if _, err := h.Agents.SaveAgentWithVcs(agent, sessionUsername(c), strings.TrimSpace(b.Reason), true); err != nil {
		_ = c.Error(err)
		c.JSON(agentSaveStatus(err), gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"status": "saved", "language": agent.Language})
}

func (h *Handlers) DeleteAgent(c *gin.Context) {
	name := c.Param("name")
	if services.IsProtectedOnboardingAgentName(name) {
		c.JSON(http.StatusConflict, gin.H{"error": services.ErrProtectedOnboardingAgent.Error()})
		return
	}
	if err := h.Agents.Delete(name); err != nil {
		_ = c.Error(err)
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"status": "deleted"})
}

// renameAgentResp is the RenameAgent success payload: agent fields plus the
// count of WorkflowDef rows whose Def and/or Version graphs were rewritten.
type renameAgentResp struct {
	services.Agent
	UpdatedWorkflowCount int `json:"updatedWorkflowCount"`
}

// RenameAgent atomically renames an existing Agent to the name in the body.
func (h *Handlers) RenameAgent(c *gin.Context) {
	old := c.Param("name")
	var b struct {
		Name string `json:"name"`
	}
	if err := c.ShouldBindJSON(&b); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	if services.IsProtectedOnboardingAgentName(old) || services.IsProtectedOnboardingAgentName(b.Name) {
		c.JSON(http.StatusConflict, gin.H{"error": services.ErrProtectedOnboardingAgent.Error()})
		return
	}
	name, err := services.NormalizeAndValidateAgentName(b.Name)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	if services.IsProtectedOnboardingAgentName(name) {
		c.JSON(http.StatusConflict, gin.H{"error": services.ErrProtectedOnboardingAgent.Error()})
		return
	}
	if !h.Agents.Exists(old) {
		c.JSON(http.StatusNotFound, gin.H{"error": "not found"})
		return
	}
	if name != old && h.Agents.Exists(name) {
		c.JSON(http.StatusConflict, gin.H{"error": "agent already exists"})
		return
	}
	if err := h.Agents.Rename(old, name); err != nil {
		_ = c.Error(err)
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	updatedWorkflowCount := 0
	if h.WF != nil && name != old {
		n, err := h.WF.RenameAgentProfileRefs(old, name)
		if err != nil {

			if rbErr := h.Agents.Rename(name, old); rbErr != nil {
				_ = c.Error(err)
				_ = c.Error(rbErr)
				c.JSON(http.StatusInternalServerError, gin.H{
					"error": err.Error() + "; rename rollback failed: " + rbErr.Error(),
				})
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
	raw, err := h.Agents.ExportZIP(name)
	if err != nil {
		if strings.Contains(err.Error(), "not found") {
			c.JSON(http.StatusNotFound, gin.H{"error": "not found"})
			return
		}
		_ = c.Error(err)
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	c.Header("Content-Type", "application/zip")
	c.Header("Content-Disposition", "attachment; filename="+name+".zip")
	c.Data(http.StatusOK, "application/zip", raw)
}

// ImportAgent accepts a multipart ZIP and creates or overwrites an agent.
func (h *Handlers) ImportAgent(c *gin.Context) {
	file, err := c.FormFile("file")
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "file is required"})
		return
	}
	targetName := strings.TrimSpace(c.PostForm("targetName"))
	if targetName == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "targetName is required"})
		return
	}
	mode := services.ImportZIPMode(strings.TrimSpace(c.PostForm("mode")))
	if mode == "" {
		mode = services.ImportZIPCreate
	}

	if mode == services.ImportZIPCreate {
		normalized, err := services.NormalizeAndValidateAgentName(targetName)
		if err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
			return
		}
		targetName = normalized
	}

	f, err := file.Open()
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	raw, err := io.ReadAll(f)
	_ = f.Close()
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}

	agent, err := h.Agents.ImportZIP(raw, targetName, mode)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, agent)
}
