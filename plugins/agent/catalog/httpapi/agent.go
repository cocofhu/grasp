package httpapi

import (
	"encoding/json"
	"errors"
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"

	apperr "github.com/cocofhu/grasp/kernel/errors"
	agentcodes "github.com/cocofhu/grasp/plugins/agent/api/errcodes"
	"github.com/cocofhu/grasp/plugins/agent/api/grants"
	agentapi "github.com/cocofhu/grasp/plugins/agent/catalog/api"
	"github.com/cocofhu/grasp/plugins/agent/catalog/api/clicatalog"
	"github.com/cocofhu/grasp/plugins/agent/catalog/api/profile"
	"github.com/cocofhu/grasp/plugins/agent/credentials/api/envauth"
	"github.com/cocofhu/grasp/plugins/agent/modelconfig/api/modelrouting"
)

// Catalog provides the profile and workspace operations used by the Agent routes.
type Catalog interface {
	agentapi.Profiles
	agentapi.Workspace
}

type Handlers struct {
	Transport
	Catalog Catalog
}

type Transport struct {
	Username                  func(*gin.Context) string
	WriteError                func(*gin.Context, error)
	WriteErrorStatus          func(*gin.Context, int, error)
	InvalidBody, FileRequired error
}

type studioAgent struct {
	agentapi.Agent
	Revision string `json:"revision"`
}

func forStudio(a agentapi.Agent) studioAgent {
	return studioAgent{Agent: a, Revision: agentapi.StudioRevision(a)}
}

func (h Handlers) ListAgents(c *gin.Context) {
	agents, err := h.Catalog.List()
	if err != nil {
		h.WriteError(c, catalogUnavailable(err))
		return
	}
	result := make([]studioAgent, len(agents))
	for i, agent := range agents {
		result[i] = forStudio(agent)
	}
	c.JSON(http.StatusOK, result)
}

func catalogUnavailable(err error) error {
	return apperr.Wrap(err, http.StatusServiceUnavailable, apperr.APIServiceUnavailable, "could not read the agent catalog", nil)
}

func (h Handlers) lookupAgent(c *gin.Context, name string) (agentapi.Agent, bool) {
	a, ok, err := h.Catalog.Lookup(name)
	if err != nil {
		h.WriteError(c, catalogUnavailable(err))
		return agentapi.Agent{}, false
	}
	if !ok {
		h.WriteError(c, apperr.New(http.StatusNotFound, agentcodes.AgentNotFound, "agent not found", map[string]any{"agent": name}))
	}
	return a, ok
}

func (h Handlers) GetAgent(c *gin.Context) {
	if a, ok := h.lookupAgent(c, c.Param("name")); ok {
		c.JSON(http.StatusOK, forStudio(a))
	}
}

type agentBody struct {
	ModelBinding       *modelrouting.AgentBinding `json:"modelBinding"`
	Name               string                     `json:"name"`
	CredentialBindings map[string]*string         `json:"credentialBindings,omitempty"`
	AcpBackend         string                     `json:"acpBackend"`
	Files              []agentapi.AgentFile       `json:"files"`
	MCP                []agentapi.MCPServer       `json:"mcp"`
	Env                map[string]string          `json:"env"`
	Layout             agentapi.AgentLayout       `json:"layout"`
	Capabilities       *grants.AgentCapabilities  `json:"capabilities"`
	Icon               *agentapi.AgentIcon        `json:"icon,omitempty"`
	Reason             string                     `json:"reason,omitempty"`
	Revision           *string                    `json:"revision,omitempty"`
}

func (b *agentBody) UnmarshalJSON(data []byte) error {
	if err := profile.RejectEmojiIdentity(data); err != nil {
		return err
	}
	if err := profile.RejectUnknownIconFields(data); err != nil {
		return err
	}
	type plain agentBody
	var next plain
	if err := json.Unmarshal(data, &next); err != nil {
		return err
	}
	if err := profile.ValidateAgentIcon(next.Icon); err != nil {
		return err
	}
	*b = agentBody(next)
	return nil
}

func (b agentBody) toAgent(name string) agentapi.Agent {
	return agentapi.Agent{
		Name: name, CredentialBindings: b.CredentialBindings, AcpBackend: clicatalog.Backend(b.AcpBackend), ModelBinding: b.ModelBinding,
		Files: b.Files, MCP: b.MCP, Env: b.Env, Layout: b.Layout, Capabilities: b.Capabilities,
		Icon: b.Icon,
	}
}

// agentSaveStatus maps Agent save errors to HTTP status.
func agentSaveStatus(err error) int {
	if errors.Is(err, profile.ErrAgentConfigTooLarge) {
		return http.StatusRequestEntityTooLarge
	}
	if errors.Is(err, profile.ErrInvalidAcpBackend) || errors.Is(err, profile.ErrInvalidAgent) {
		return http.StatusBadRequest
	}
	return http.StatusInternalServerError
}

// CreateAgent registers a new user-defined Agent.
func (h Handlers) CreateAgent(c *gin.Context) {
	var b agentBody
	if err := c.ShouldBindJSON(&b); err != nil {
		h.WriteError(c, h.InvalidBody)
		return
	}
	name, err := profile.NormalizeAndValidateAgentName(b.Name)
	if err != nil {
		h.WriteErrorStatus(c, http.StatusBadRequest, err)
		return
	}
	a, err := h.Catalog.Create(b.toAgent(name))
	if errors.Is(err, profile.ErrAgentExists) {
		h.WriteError(c, apperr.New(http.StatusConflict, agentcodes.AgentNameTaken, "agent already exists", nil))
		return
	}
	if err != nil {
		h.WriteErrorStatus(c, agentSaveStatus(err), err)
		return
	}
	c.JSON(http.StatusCreated, forStudio(a))
}

func (h Handlers) SaveAgent(c *gin.Context) {
	var b agentBody
	if err := c.ShouldBindJSON(&b); err != nil {
		h.WriteError(c, h.InvalidBody)
		return
	}
	name := c.Param("name")
	agent := b.toAgent(name)
	if err := envauth.RejectSecretEnvKeys(agent.Env); err != nil {
		h.WriteError(c, err)
		return
	}
	if b.Revision != nil {
		revision, err := h.Catalog.SaveStudioAgent(agent, *b.Revision, h.Username(c), strings.TrimSpace(b.Reason))
		if errors.Is(err, agentapi.ErrStudioConflict) {
			h.WriteError(c, apperr.Wrap(err, http.StatusConflict, apperr.RequestConflict, "agent changed since it was opened", nil))
			return
		}
		if err != nil {
			h.WriteErrorStatus(c, agentSaveStatus(err), err)
			return
		}
		c.JSON(http.StatusOK, gin.H{"status": "saved", "revision": revision})
		return
	}
	if _, err := h.Catalog.SaveAgentWithVcs(agent, h.Username(c), strings.TrimSpace(b.Reason), true); err != nil {
		h.WriteErrorStatus(c, agentSaveStatus(err), err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"status": "saved"})
}

func (h Handlers) DeleteAgent(c *gin.Context) {
	name := c.Param("name")
	if err := h.Catalog.Delete(name); err != nil {
		h.WriteError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"status": "deleted"})
}

// RenameAgent atomically renames an existing Agent to the name in the body.
func (h Handlers) RenameAgent(c *gin.Context) {
	old := c.Param("name")
	var b struct {
		Name string `json:"name"`
	}
	if err := c.ShouldBindJSON(&b); err != nil {
		h.WriteError(c, h.InvalidBody)
		return
	}
	name, err := profile.NormalizeAndValidateAgentName(b.Name)
	if err != nil {
		h.WriteErrorStatus(c, http.StatusBadRequest, err)
		return
	}
	if _, ok := h.lookupAgent(c, old); !ok {
		return
	}
	if name != old && h.Catalog.Exists(name) {
		h.WriteError(c, apperr.New(http.StatusConflict, agentcodes.AgentNameTaken, "agent already exists", nil))
		return
	}
	if err := h.Catalog.Rename(old, name); err != nil {
		h.WriteError(c, err)
		return
	}
	a, ok := h.lookupAgent(c, name)
	if !ok {
		return
	}
	c.JSON(http.StatusOK, forStudio(a))
}

// ExportAgent streams a ZIP export of one agent (on-disk state only).
func (h Handlers) ExportAgent(c *gin.Context) {
	name := c.Param("name")
	raw, err := h.Catalog.ExportZIP(name)
	if err != nil {
		if strings.Contains(err.Error(), "not found") {
			h.WriteError(c, apperr.New(http.StatusNotFound, agentcodes.AgentNotFound, "agent not found", map[string]any{"agent": c.Param("name")}))
			return
		}
		h.WriteError(c, err)
		return
	}
	c.Header("Content-Type", "application/zip")
	c.Header("Content-Disposition", "attachment; filename="+name+".zip")
	c.Data(http.StatusOK, "application/zip", raw)
}

// ImportAgent accepts a multipart ZIP and creates or overwrites an agent.
func (h Handlers) ImportAgent(c *gin.Context) {
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, profile.AgentZIPMaxRequestBytes)
	file, err := c.FormFile("file")
	if err != nil {
		var tooLarge *http.MaxBytesError
		if errors.As(err, &tooLarge) {
			h.WriteError(c, profile.ErrAgentZIPBudget)
			return
		}
		h.WriteError(c, h.FileRequired)
		return
	}
	targetName := strings.TrimSpace(c.PostForm("targetName"))
	if targetName == "" {
		h.WriteError(c, apperr.New(http.StatusBadRequest, agentcodes.AgentTargetNameRequired, "targetName is required", nil))
		return
	}
	mode := agentapi.ImportZIPMode(strings.TrimSpace(c.PostForm("mode")))
	if mode == "" {
		mode = agentapi.ImportZIPCreate
	}

	if mode == agentapi.ImportZIPCreate {
		normalized, err := profile.NormalizeAndValidateAgentName(targetName)
		if err != nil {
			h.WriteErrorStatus(c, http.StatusBadRequest, err)
			return
		}
		targetName = normalized
	}

	f, err := file.Open()
	if err != nil {
		h.WriteErrorStatus(c, http.StatusBadRequest, err)
		return
	}
	defer func() { _ = f.Close() }()
	agent, err := h.Catalog.ImportZIPReader(f, file.Size, targetName, mode)
	if err != nil {
		h.WriteErrorStatus(c, http.StatusBadRequest, err)
		return
	}
	c.JSON(http.StatusOK, forStudio(agent))
}
