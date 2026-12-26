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
	"github.com/cocofhu/grasp/plugins/http/mount"
)

func writeModelCatalogUnavailable(c *gin.Context, cause error) {
	writeError(c, apperr.Wrap(cause, http.StatusServiceUnavailable, agentcodes.ModelCatalogUnavailable, "model catalog unavailable", nil))
}

func (h *Handlers) writePreviewModelCatalog(c *gin.Context, agent agentapi.Agent) {
	if h.ModelConfigurations == nil || h.ModelConnections == nil {
		writeModelCatalogUnavailable(c, nil)
		return
	}
	configs, err := h.ModelConfigurations.List()
	if err != nil {
		writeModelCatalogUnavailable(c, err)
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
	row, err := h.Conversation.SessionRecord(c.Param("id"), c.GetString(mount.DrawerUserKey))
	if err != nil {
		writePublicServiceError(c, http.StatusInternalServerError, err)
		return
	}
	if row.AgentName == "" || h.Agents == nil {
		writeModelCatalogUnavailable(c, nil)
		return
	}
	agent, found, err := h.Agents.Lookup(row.AgentName)
	if err != nil || !found {
		writeModelCatalogUnavailable(c, err)
		return
	}
	h.writePreviewModelCatalog(c, h.Agents.Effective(agent))
}
