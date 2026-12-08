package handlers

import (
	"context"
	"github.com/cocofhu/grasp/internal/visitmodel"
	"net/http"
	"slices"

	sandboxapi "github.com/cocofhu/grasp/internal/sandbox/api"

	agentapi "github.com/cocofhu/grasp/internal/agentcatalog/api"

	"github.com/cocofhu/grasp/internal/apperr"
	"github.com/cocofhu/grasp/internal/clicatalog"
	"github.com/cocofhu/grasp/internal/modelrouting"
	"github.com/cocofhu/grasp/internal/models"
	shareapi "github.com/cocofhu/grasp/internal/share/api"
	gateshare "github.com/cocofhu/grasp/internal/share/presentation"
	solorecords "github.com/cocofhu/grasp/internal/solo"
	soloapi "github.com/cocofhu/grasp/internal/solo/api"
	"github.com/gin-gonic/gin"
)

func (h *Handlers) previewModelAgent(name string) (agentapi.Agent, bool) {
	if name == "" || h.Agents == nil {
		return agentapi.Agent{}, false
	}
	agent, found := h.Agents.Get(name)
	if !found {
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
	connections := make(map[string]modelrouting.Connection)
	connectionModels := make(map[string]map[string]bool)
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
				if connectionModels[conn.ID] == nil {
					connectionModels[conn.ID] = make(map[string]bool)
					connections[conn.ID] = modelrouting.Connection{
						ID: conn.ID, Name: conn.Name, ProviderID: conn.ProviderID, Models: conn.Models, State: conn.State,
					}
				}
				for _, id := range append([]string{binding.ModelID}, binding.AuxiliaryModelIDs...) {
					connectionModels[conn.ID][id] = true
				}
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
		efforts[config.ID] = make(map[string][]string)
		for _, id := range append([]string{binding.ModelID}, binding.AuxiliaryModelIDs...) {
			options := modelrouting.ReasoningEfforts(backend, id, original)
			if config.Backend == modelrouting.BackendOpenCode {
				options = modelrouting.SessionEffortChoices(options, binding.ToolSettings.ModelEfforts[id])
			}
			efforts[config.ID][id] = options
		}
		config.Binding.CredentialID = ""
		config.Binding.ToolSettings = modelrouting.ToolSettings{Site: site}
		allowed = append(allowed, config)
	}
	pickerConnections := make([]modelrouting.Connection, 0, len(connections))
	for id, conn := range connections {
		conn.Models = slices.DeleteFunc(slices.Clone(conn.Models), func(model modelrouting.Model) bool {
			return !connectionModels[id][model.ID]
		})
		pickerConnections = append(pickerConnections, conn)
	}
	var agentBinding *modelrouting.Binding
	if binding := agent.ModelBinding; binding != nil && binding.Kind == modelrouting.BindingConfiguration {
		agentBinding = &modelrouting.Binding{
			Kind: binding.Kind, ConfigurationID: binding.ConfigurationID,
			ConfigurationIDs: binding.ConfigurationIDs, AllConfigurations: binding.AllConfigurations,
		}
	}
	c.Header("Cache-Control", "no-store")
	c.JSON(http.StatusOK, gin.H{
		"agent":          gin.H{"name": agent.Name, "modelBinding": agentBinding},
		"configurations": allowed, "connections": pickerConnections, "cliModels": cli,
		"cliFailed": cliFailed, "efforts": efforts, "unavailableConfigurationIds": unavailable,
	})
}

func (h *Handlers) SoloEmbedModelCatalog(c *gin.Context) {
	row, err := h.Solo.Require(c.Param("id"), c.GetString(soloEmbedUserKey))
	if err != nil {
		writePublicServiceError(c, http.StatusInternalServerError, err)
		return
	}
	agent, found := h.previewModelAgent(row.AgentName)
	h.writePreviewModelCatalog(c, agent, found)
}

func (h *Handlers) ownerEmbedUser(ctx context.Context, token, runID, nodeID string) (string, bool) {
	if h.Embed != nil {
		claims, ok := h.Embed.LookupSession(ctx, token)
		if ok && claims.Kind == shareapi.EmbedSession && claims.RunID == runID && claims.NodeID == nodeID && claims.Username != "" {
			return claims.Username, true
		}
	}
	return "", false
}

// AuthorizeEmbedNode restricts drawer operations to the owner's exact node.
func (h *Handlers) AuthorizeEmbedNode(c *gin.Context) {
	c.Header("Cache-Control", "no-store")
	user, ok := h.ownerEmbedUser(c.Request.Context(), bearer(c.GetHeader("Authorization")), c.Param("id"), c.Param("nodeId"))
	if !ok {
		c.Abort()
		writeLegacyError(c, errEmbedSessionInvalid, "invalid_session", nil)
		return
	}
	c.Set(soloEmbedUserKey, user)
}

func (h *Handlers) EmbedVisitModelCatalog(c *gin.Context) {
	agent, found := h.visitModelAgent(c.Param("id"), c.Param("nodeId"))
	h.writePreviewModelCatalog(c, agent, found)
}

func (h *Handlers) PublicAppPreviewModelCatalog(c *gin.Context) {
	if !h.publicRateLimit(c, gateshare.RateBucketPreview) {
		return
	}
	link, sb := h.publicAppShare(c)
	if link == nil {
		return
	}
	if link.PreviewChatMode == models.PreviewChatIsolated {
		h.writePreviewGuestModelCatalog(c, sb)
		return
	}
	var agent agentapi.Agent
	var found bool
	if sb.Solo {
		agent, found = h.previewModelAgent(sb.Profile)
	} else {
		agent, found = h.visitModelAgent(link.RunID, link.NodeID)
	}
	h.writePreviewModelCatalog(c, agent, found)
}

// PublicAppPreviewModel only acts on the original conversation of a main link.
// Independent visitor selections travel on the isolated chat connection.
func (h *Handlers) PublicAppPreviewModel(c *gin.Context) {
	if !h.publicRateLimit(c, gateshare.RateBucketPreview) {
		return
	}
	link, sb := h.publicAppShare(c)
	if link == nil {
		return
	}
	if link.PreviewChatMode != models.PreviewChatMain {
		writeError(c, errMainChatPrivate)
		return
	}
	c.Header("Cache-Control", "no-store")
	var body visitModelBody
	if c.Request.Method == http.MethodPost && c.ShouldBindJSON(&body) != nil {
		writeLegacyError(c, errInvalidRequestBody, "invalid_body", nil)
		return
	}
	solo := sb.Solo
	if !solo {
		state, active := h.workflowPreviewDialogue(link.RunID, link.NodeID)
		if !active || state.Iteration != link.Iteration {
			writeError(c, errMainChatUnavailable)
			return
		}
	}
	if c.Request.Method == http.MethodGet {
		choice, err := h.mainPreviewModel(link, sb)
		if err != nil {
			writePublicServiceError(c, http.StatusInternalServerError, err)
			return
		}
		c.JSON(http.StatusOK, choice)
		return
	}
	if solo {
		if h.Solo == nil {
			writeLegacyError(c, errSoloUnavailable, "unavailable", nil)
			return
		}
		row, err := h.Solo.SetCurrentModelRouteSettings(c.Request.Context(), sb.ThreadID, link.CreatedBy, body.ConfigurationID, body.ModelID, body.ReasoningEffort, body.ServiceTier)
		if err != nil {
			writePublicServiceError(c, http.StatusInternalServerError, err)
			return
		}
		c.JSON(http.StatusOK, soloPreviewModel(solorecords.PresentSession(&row.SoloSession), row.ServiceTiers))
		return
	}
	agent, found := h.visitModelAgent(link.RunID, link.NodeID)
	if !found {
		writeError(c, apperr.New(http.StatusServiceUnavailable, apperr.ModelChoiceUnavailable, "model choice unavailable", nil))
		return
	}
	choice, err := h.VisitModels.Set(agent, link.RunID, link.NodeID, link.Iteration, body.ConfigurationID, body.ModelID, body.ReasoningEffort, body.ServiceTier)
	if err != nil {
		writePublicServiceError(c, http.StatusInternalServerError, err)
		return
	}
	c.JSON(http.StatusOK, choice)
}

func (h *Handlers) mainPreviewModel(link *shareapi.Link, sb sandboxapi.PreviewBinding) (visitmodel.VisitModelChoice, error) {
	if sb.Solo {
		if h.Solo == nil {
			return visitmodel.VisitModelChoice{}, errSoloUnavailable
		}
		row, err := h.Solo.Require(sb.ThreadID, link.CreatedBy)
		if err != nil {
			return visitmodel.VisitModelChoice{}, err
		}
		return soloPreviewModel(solorecords.PresentSession(row), h.Solo.ServiceTiers(row)), nil
	}
	return h.VisitModels.Get(link.RunID, link.NodeID, link.Iteration)
}

func soloPreviewModel(row soloapi.SessionRecord, tiers []string) visitmodel.VisitModelChoice {
	choice := visitmodel.VisitModelChoice{
		CurrentConfigurationID: row.CurrentConfigurationID, CurrentModelID: row.CurrentModelID,
		CurrentModelSet: row.CurrentModelSet, ReasoningEffort: row.ReasoningEffort, ServiceTier: row.ServiceTier, ServiceTiers: tiers, ModelNotice: row.ModelNotice,
	}
	if !row.CurrentModelSet {
		choice.CurrentConfigurationID = row.InitialConfigurationID
		choice.CurrentModelID = row.InitialModelID
		choice.CurrentModelSet = row.InitialModelID != ""
	}
	return choice
}
