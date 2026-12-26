// Package routes owns the agent HTTP endpoints.
package routes

import (
	"github.com/gin-gonic/gin"

	agentapi "github.com/cocofhu/grasp/plugins/agent/catalog/api"
	cataloghttp "github.com/cocofhu/grasp/plugins/agent/catalog/httpapi"
	deviceapi "github.com/cocofhu/grasp/plugins/agent/credentials/api/device"
	credentialhttp "github.com/cocofhu/grasp/plugins/agent/credentials/httpapi"
	modelconfighttp "github.com/cocofhu/grasp/plugins/agent/modelconfig/httpapi"
)

type Groups interface {
	EmbeddedSession() *gin.RouterGroup
	Authenticated() *gin.RouterGroup
}

type CredentialHandlers interface {
	ClearCredential(*gin.Context)
	CreateCredential(*gin.Context)
	ListCredentials(*gin.Context)
	RemoveCredential(*gin.Context)
	RevokeCredential(*gin.Context)
	UpdateCredential(*gin.Context)
	CredentialTransport() credentialhttp.Transport
}

type InstallationHandlers interface {
	BootstrapOnboarding(*gin.Context)
	ExportInstallationAgents(*gin.Context)
	GetSharedAgent(*gin.Context)
	ImportInstallationAgents(*gin.Context)
	PutSharedAgent(*gin.Context)
}

type ModelHandlers interface {
	ConversationEmbedModelCatalog(*gin.Context)
	ListCliBackendModels(*gin.Context)
	ListMCPPresets(*gin.Context)
	ListOpenCodeProviderModels(*gin.Context)
	ListOpenCodeProviders(*gin.Context)
	CatalogRoutes() cataloghttp.Config
	ModelConfigRouteConfig() modelconfighttp.Config
}

type Handlers interface {
	CredentialHandlers
	InstallationHandlers
	ModelHandlers
}

type Inputs struct {
	Catalog interface {
		agentapi.Profiles
		agentapi.Workspace
	} `cap:"agent.catalog"`
	GitHubDevice deviceapi.GitHubDeviceFlow
	CodexDevice  deviceapi.CodexDeviceFlow
}

func Mount(g Groups, h Handlers, in Inputs) {
	api := g.Authenticated()
	if embed := g.EmbeddedSession(); embed != nil {
		embed.GET("/model-catalog", h.ConversationEmbedModelCatalog)
	}
	catalog := h.CatalogRoutes()
	if in.Catalog != nil {
		catalog.Agents = func() agentapi.Profiles { return in.Catalog }
		catalog.AgentWorkspace = func() agentapi.Workspace { return in.Catalog }
	}
	api.GET("/opencode/providers", h.ListOpenCodeProviders)
	api.GET("/opencode/providers/:provider/models", h.ListOpenCodeProviderModels)
	api.GET("/acp-backends/:backend/models", h.ListCliBackendModels)
	api.POST("/installation/bootstrap-onboarding", h.BootstrapOnboarding)
	api.GET("/installation/credentials", h.ListCredentials)
	api.POST("/installation/credentials", h.CreateCredential)
	credentialhttp.RegisterDeviceRoutes(api, h.CredentialTransport(), in.GitHubDevice, in.CodexDevice)
	api.PUT("/installation/credentials/:credentialId", h.UpdateCredential)
	api.PATCH("/installation/credentials/:credentialId", h.UpdateCredential)
	api.DELETE("/installation/credentials/:credentialId", h.ClearCredential)
	api.DELETE("/installation/credentials/:credentialId/account", h.RemoveCredential)
	api.POST("/installation/credentials/:credentialId/revoke", h.RevokeCredential)
	modelconfighttp.Register(api, h.ModelConfigRouteConfig())
	api.GET("/installation/agents/export", h.ExportInstallationAgents)
	api.POST("/installation/agents/import", h.ImportInstallationAgents)
	api.GET("/mcp-presets", h.ListMCPPresets)
	api.GET("/installation/shared-agent-config", h.GetSharedAgent)
	api.PUT("/installation/shared-agent-config", h.PutSharedAgent)

	api.GET("/agents", catalog.ListAgents)
	api.POST("/agents", catalog.CreateAgent)
	api.GET("/agents/:name/export", catalog.ExportAgent)
	api.POST("/agents/import", catalog.ImportAgent)
	api.GET("/agents/:name/workspace/revisions", catalog.ListAgentWorkspaceRevisions)
	api.GET("/agents/:name/workspace/revisions/:sha/diff", catalog.GetAgentWorkspaceRevisionDiff)
	api.POST("/agents/:name/workspace/revisions/:sha/restore", catalog.RestoreAgentWorkspaceRevision)
	api.GET("/agents/:name", catalog.GetAgent)
	api.PUT("/agents/:name", catalog.SaveAgent)
	api.POST("/agents/:name/rename", catalog.RenameAgent)
	api.DELETE("/agents/:name", catalog.DeleteAgent)
}
