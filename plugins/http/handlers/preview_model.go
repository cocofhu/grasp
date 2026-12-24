package handlers

import (
	"net/http"

	"github.com/gin-gonic/gin"

	apperr "github.com/cocofhu/grasp/kernel/errors"
	agentcodes "github.com/cocofhu/grasp/plugins/agent/api/errcodes"
	agentapi "github.com/cocofhu/grasp/plugins/agent/catalog/api"
	"github.com/cocofhu/grasp/plugins/agent/catalog/api/clicatalog"
	modelconfigapi "github.com/cocofhu/grasp/plugins/agent/modelconfig/api"
	"github.com/cocofhu/grasp/plugins/agent/modelconfig/api/modelrouting"
)

func (h *Handlers) previewModelAgent(name string) (agentapi.Agent, bool) {
	if name == "" || h.Agents == nil {
		return agentapi.Agent{}, false
	}
	agent, found, err := h.Agents.Lookup(name)
	if err != nil || !found {
		return agentapi.Agent{}, false
	}
	return h.Agents.Effective(agent), true
}

func (h *Handlers) writePreviewModelCatalog(c *gin.Context, agent agentapi.Agent, found bool) {
	if !found || h.ModelConfigurations == nil || h.ModelConnections == nil {
		writeError(c, errModelCatalogUnavailable)
		return
	}
	configs, err := h.ModelConfigurations.List()
	if err != nil {
		writeError(c, errModelCatalogUnavailable)
		return
	}
	allowed := make([]modelrouting.Configuration, 0)
	var connections modelconfigapi.CatalogConnections
	cli := make(map[string][]clicatalog.Model)
	efforts := make(map[string]map[string][]string)
	unavailable := make([]string, 0)
	cliFailed := false
	for _, config := range configs {
		if config.State != modelrouting.RoutingActive || !modelrouting.HasConfiguration(agent.ModelBinding, config.ID) {
			continue
		}
		binding := &config.Binding
		credentialID := binding.CredentialID
		var original *modelrouting.Connection
		if binding.Kind == modelrouting.BindingConnection {
			conn, err := h.ModelConnections.Get(binding.ConnectionID)
			if err == nil && conn.State == modelrouting.RoutingActive {
				credentialID = conn.CredentialID
				original = &conn
				connections.Include(conn, *binding)
			}
		}
		if h.Credentials != nil {
			key, err := h.Credentials.Get(credentialID)
			if err != nil || !key.Configured || !key.Enabled || key.RevokedAt != nil {
				unavailable = append(unavailable, config.ID)
			}
		}
		site := ""
		if binding.Kind == modelrouting.BindingPlatform {
			site = binding.ToolSettings.Site
		}
		backend := string(config.Backend)
		key := clicatalog.CatalogKey(backend, site)
		if _, loaded := cli[key]; !loaded {
			models, err := h.cliSiteModels(c.Request.Context(), backend, site)
			cli[key] = models
			cliFailed = cliFailed || err != nil
		}
		efforts[config.ID] = modelconfigapi.CatalogEfforts(config, original)
		config.Binding.CredentialID = ""
		config.Binding.ToolSettings = modelrouting.ToolSettings{Site: site}
		allowed = append(allowed, config)
	}
	c.Header("Cache-Control", "no-store")
	c.JSON(http.StatusOK, gin.H{
		"agent":          gin.H{"name": agent.Name, "modelBinding": agent.ModelBinding},
		"configurations": allowed, "connections": connections.List(), "cliModels": cli,
		"cliFailed": cliFailed, "efforts": efforts, "unavailableConfigurationIds": unavailable,
	})
}

func (h *Handlers) ConversationEmbedModelCatalog(c *gin.Context) {
	row, err := h.Conversation.SessionRecord(c.Param("id"), c.GetString(conversationEmbedUserKey))
	if err != nil {
		writePublicServiceError(c, http.StatusInternalServerError, err)
		return
	}
	agent, found := h.previewModelAgent(row.AgentName)
	h.writePreviewModelCatalog(c, agent, found)
}

var errModelCatalogUnavailable = apperr.New(http.StatusServiceUnavailable, agentcodes.ModelCatalogUnavailable, "model catalog unavailable", nil)
