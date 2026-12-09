// Package router wires HTTP routes to handlers.
package router

import (
	"net/http"
	"os"
	"regexp"
	"strings"
	"time"

	"github.com/cocofhu/grasp/internal/apperr"
	"github.com/cocofhu/grasp/internal/artifact/httpapi"
	"github.com/cocofhu/grasp/internal/config"
	"github.com/cocofhu/grasp/internal/handlers"
	"github.com/cocofhu/grasp/internal/identity/httpapi/apikey"
	"github.com/cocofhu/grasp/internal/lang"
	"github.com/cocofhu/grasp/internal/shutdown"

	"github.com/gin-gonic/gin"
	"github.com/rs/zerolog/log"
)

// New builds the platform gin engine with all routes registered, behind the
// preview host split: preview hosts are a separate trust boundary.
func New(h *handlers.Handlers, getConfig func() *config.Config) http.Handler {
	return h.PreviewExposeRouter(newPlatform(h, getConfig))
}

func newPlatform(h *handlers.Handlers, getConfig func() *config.Config) *gin.Engine {
	r := gin.New()
	r.Use(gin.Recovery())
	r.Use(errorLogger())
	r.Use(cors())
	var server config.ServerConfig
	if cfg := getConfig(); cfg != nil {
		server = cfg.Server
	}
	if err := r.SetTrustedProxies(server.TrustedProxyRanges()); err != nil {
		_ = r.SetTrustedProxies(nil)
		log.Error().Msg("invalid trusted proxy configuration, forwarded client IP headers disabled")
	}

	// Vite-built SPA assets and self-hosted fonts, baked into the image at
	// ./web/dist (see server/Dockerfile). Served from the filesystem, not
	// embedded. /fonts must be mounted (and excluded from SPA NoRoute below)
	// so woff2 is not swallowed as index.html (OTS / Failed to decode).
	r.Static("/assets", "./web/dist/assets")
	r.Static("/fonts", "./web/dist/fonts")
	r.StaticFile("/favicon.ico", "./web/dist/favicon.ico")
	serveWorkspaceSPA := workspaceSPA(h.FrameAncestors)
	r.GET("/", serveWorkspaceSPA)
	r.HEAD("/", serveWorkspaceSPA)

	plugins := newPluginRoutes(h.Plugins)
	registerSessionAPI(r, h, plugins)
	registerMCPAndEmbedRoutes(r, h, plugins)
	registerInfrastructureRoutes(r, h)
	registerSandboxTransportRoutes(r, h)
	registerPublicApprovalRoutes(r, h, plugins)
	plugins.requireMounted()

	// SPA fallback: serve index.html for unknown non-API paths so vue-router
	// deep links work; real API/asset/mcp misses still 404.
	r.NoRoute(func(c *gin.Context) {
		p := c.Request.URL.Path
		if strings.HasPrefix(p, "/assets/") ||
			strings.HasPrefix(p, "/fonts/") ||
			strings.HasPrefix(p, "/api/") ||
			strings.HasPrefix(p, "/v1/") ||
			strings.HasPrefix(p, "/mcp/") ||
			strings.HasPrefix(p, "/sandbox/") ||
			strings.HasPrefix(p, "/sandbox-bridge/") ||
			strings.HasPrefix(p, "/sandbox-vnc/") ||
			strings.HasPrefix(p, "/sandbox-audio/") ||
			strings.HasPrefix(p, "/preview/") ||
			strings.HasPrefix(p, "/preview-vnc/") ||
			strings.HasPrefix(p, "/embed/") ||
			strings.HasPrefix(p, "/embed-api/") ||
			isPublicApprovalPath(p) || isRetiredPublicGatePath(p) {
			// /mcp/ covers every platform MCP host
			c.String(http.StatusNotFound, "not found: %s", p)
			return
		}
		serveWorkspaceSPA(c)
	})

	return r
}

func registerSessionAPI(r *gin.Engine, h *handlers.Handlers, plugins *pluginRoutes) {
	api := r.Group("/api")
	api.Use(drainMiddleware(h))
	if h.Auth != nil {
		api.Use(h.Auth.APIMiddleware())
	}
	registerAccountAndPlatformRoutes(api, h)
	registerWorkspaceRoutes(api, h)
	registerProjectRoutes(api, h)
	registerSoloRoutes(api, h, plugins)
	registerWorkflowRoutes(api, h, plugins)
	registerRunRoutes(api, h, plugins)
	registerCatalogRoutes(api, h)
	registerSandboxRoutes(api, h)
	plugins.mountNew(api)
}

func registerAccountAndPlatformRoutes(api *gin.RouterGroup, h *handlers.Handlers) {
	if h.Auth != nil {
		api.POST("/auth/login", h.Auth.LoginHandler)
		api.POST("/auth/logout", h.Auth.LogoutHandler)
		api.GET("/auth/me", h.Auth.MeHandler)
		api.GET("/auth/setup", h.Auth.SetupStatusHandler)
		api.POST("/auth/setup", h.Auth.SetupHandler)
		api.PUT("/auth/password", h.Auth.ChangePasswordHandler)

		accounts := api.Group("/admin/accounts")
		accounts.GET("", h.Auth.ListAccountsHandler)
		accounts.POST("", h.Auth.CreateAccountHandler)
		accounts.PATCH("/:username", h.Auth.UpdateAccountHandler)
		accounts.PUT("/:username/password", h.Auth.ResetPasswordHandler)
	}

	api.GET("/health", h.Health)
	api.GET("/live", h.Live)
	api.GET("/stats/token", h.GetGlobalTokenStats)
	api.GET("/stats/token/events", h.ListTokenUsageEvents)
	api.GET("/stats/token/pricing", h.GetTokenPricing)
	api.PUT("/stats/token/pricing", h.UpdateTokenPricing)
	api.GET("/stats/platform-status", h.PlatformStatus)

	api.GET("/settings", h.GetSettings)
	api.PUT("/settings", h.UpdateSettings)

	api.GET("/notifications", h.ListNotifications)
	api.POST("/notifications/read", h.MarkNotificationRead)
	api.POST("/notifications/read-all", h.MarkAllNotificationsRead)

	api.GET("/ssh-gateway", h.GetSSHGateway)
	api.GET("/me/ssh-keys", h.ListSSHKeys)
	api.POST("/me/ssh-keys", h.AddSSHKey)
	api.DELETE("/me/ssh-keys/:id", h.DeleteSSHKey)

	api.GET("/opencode/providers", h.ListOpenCodeProviders)
	api.GET("/opencode/providers/:provider/models", h.ListOpenCodeProviderModels)
	api.GET("/acp-backends/:backend/models", h.ListCliBackendModels)
}

func registerWorkspaceRoutes(api *gin.RouterGroup, h *handlers.Handlers) {
	api.GET("/workspace/maintenance", h.WorkspaceMaintenance)
	api.POST("/workspace/maintenance", h.WorkspaceMaintenance)
	api.GET("/workspace", h.GetWorkspace)
	api.GET("/workspace/run-tags", h.ListRunTags)
	api.GET("/workspace/audit", h.ListAudit)
	api.GET("/workspace/audit/facets", h.ListAuditFacets)
	api.GET("/workspace/audit/export", h.ExportAudit)
	api.PUT("/workspace", h.UpdateWorkspace)
	api.PATCH("/workspace", h.UpdateWorkspace)
	api.POST("/workspace/bootstrap-onboarding", h.BootstrapOnboarding)
	api.GET("/workspace/credentials", h.ListCredentials)
	api.POST("/workspace/credentials", h.CreateCredential)
	api.GET("/workspace/credentials/github/device", h.GitHubDeviceStatus)
	api.POST("/workspace/credentials/github/device", h.StartGitHubDevice)
	api.POST("/workspace/credentials/github/device/:sessionId/poll", h.PollGitHubDevice)
	api.DELETE("/workspace/credentials/github/device/:sessionId", h.CancelGitHubDevice)
	api.GET("/workspace/credentials/codex/device", h.CodexDeviceStatus)
	api.POST("/workspace/credentials/codex/device", h.StartCodexDevice)
	api.POST("/workspace/credentials/codex/device/:sessionId/poll", h.PollCodexDevice)
	api.DELETE("/workspace/credentials/codex/device/:sessionId", h.CancelCodexDevice)
	api.PUT("/workspace/credentials/:credentialId", h.UpdateCredential)
	api.PATCH("/workspace/credentials/:credentialId", h.UpdateCredential)
	api.DELETE("/workspace/credentials/:credentialId", h.ClearCredential)
	api.DELETE("/workspace/credentials/:credentialId/account", h.RemoveCredential)
	api.POST("/workspace/credentials/:credentialId/revoke", h.RevokeCredential)
	modelConnections := &handlers.ModelConnectionHandlers{Service: h.ModelConnections}
	api.GET("/workspace/model-connections", modelConnections.List)
	api.POST("/workspace/model-connections", modelConnections.Create)
	api.GET("/workspace/model-connections/:connectionId", modelConnections.Get)
	api.GET("/workspace/model-connections/:connectionId/models", modelConnections.Models)
	api.PUT("/workspace/model-connections/:connectionId", modelConnections.Update)
	api.PATCH("/workspace/model-connections/:connectionId", modelConnections.Update)
	api.DELETE("/workspace/model-connections/:connectionId", modelConnections.Delete)
	modelConfigurations := &handlers.ModelConfigurationHandlers{Service: h.ModelConfigurations}
	api.GET("/workspace/model-configurations", modelConfigurations.List)
	api.POST("/workspace/model-configurations", modelConfigurations.Create)
	api.GET("/workspace/model-configurations/:configurationId", modelConfigurations.Get)
	api.PUT("/workspace/model-configurations/:configurationId", modelConfigurations.Update)
	api.DELETE("/workspace/model-configurations/:configurationId", modelConfigurations.Delete)
	api.GET("/workspace/tool-capabilities", modelConnections.Capabilities)
	api.GET("/workspace/agents/export", h.ExportWorkspaceAgents)
	api.POST("/workspace/agents/import", h.ImportWorkspaceAgents)
	api.GET("/mcp-presets", h.ListMCPPresets)
	api.GET("/workspace/shared-agent-config", h.GetSharedAgent)
	api.PUT("/workspace/shared-agent-config", h.PutSharedAgent)

	api.GET("/agent-teams/templates", h.ListAgentTeamTemplates)
	api.POST("/agent-teams/bootstrap", h.BootstrapAgentTeam)
	api.GET("/agent-teams/bootstrap/:id", h.GetAgentTeamBootstrap)
	api.POST("/agent-teams/bootstrap/:id/retry", h.RetryAgentTeamBootstrap)
}

func registerProjectRoutes(api *gin.RouterGroup, h *handlers.Handlers) {
	api.GET("/projects", h.ListProjects)
	api.POST("/projects", h.CreateProject)
	api.GET("/projects/:id", h.GetProject)
	api.PUT("/projects/:id", h.UpdateProject)
	api.DELETE("/projects/:id", h.DeleteProject)
}

func registerSoloRoutes(api *gin.RouterGroup, h *handlers.Handlers, plugins *pluginRoutes) {
	api.GET("/solo/sessions", h.ListSoloSessions)
	api.POST("/solo/sessions", h.CreateSoloSession)
	api.GET("/solo/sessions/:id", h.GetSoloSession)
	api.PATCH("/solo/sessions/:id", h.PatchSoloSession)
	api.DELETE("/solo/sessions/:id", h.DeleteSoloSession)
	api.POST("/solo/sessions/:id/close", h.CloseSoloSession)
	api.POST("/solo/sessions/:id/restart", h.RestartSoloSession)
	api.POST("/solo/sessions/:id/stop", h.StopSoloSession)
	api.POST("/solo/sessions/:id/resume", h.ResumeSoloSession)
	api.POST("/solo/sessions/:id/wake", h.WakeSoloSession)
	api.PUT("/solo/sessions/:id/keep-alive", h.SetSoloKeepAlive)
	api.GET("/solo/sessions/:id/messages", h.ListSoloMessages)
	api.GET("/solo/sessions/:id/resources", h.GetSoloResources)
	api.GET("/solo/sessions/:id/changes", h.SoloWorkspaceChanges)
	api.POST("/solo/sessions/:id/changes/refresh", h.SoloWorkspaceChanges)
	api.GET("/solo/sessions/:id/changes/:snapshotId/files/:fileId", h.SoloWorkspaceChanges)
	api.GET("/solo/sessions/:id/task-info", h.GetSoloTaskInfo)
	api.POST("/solo/sessions/:id/embed-ticket", h.CreateSoloEmbedTicket)
	api.POST("/solo/sessions/:id/preview-share", h.ManageAppPreviewShare)
	api.DELETE("/solo/sessions/:id/preview-share", h.ManageAppPreviewShare)
	api.GET("/solo/sessions/:id/env", h.GetSoloEnv)
	plugins.claim(api, http.MethodGet, "/solo/sessions/:id/references/search", h.SoloReferenceScope)
	plugins.claim(api, http.MethodGet, "/solo/references/search", h.LaunchReferenceScope)
	api.POST("/solo/sessions/:id/model", h.SetSoloSessionModel)
	api.POST("/solo/sessions/:id/turns", h.StartSoloTurn)
	api.POST("/solo/sessions/:id/turns/cancel", h.CancelSoloTurn)
	api.PUT("/solo/sessions/:id/queue", h.ReorderSoloQueue)
	api.DELETE("/solo/sessions/:id/queue/:turnId", h.RemoveSoloQueued)
	api.POST("/solo/sessions/:id/queue/:turnId/steer", h.SteerSoloQueued)
	api.GET("/solo/sessions/:id/chat", h.SoloChat)
}

func registerWorkflowRoutes(api *gin.RouterGroup, h *handlers.Handlers, plugins *pluginRoutes) {
	api.GET("/workflows/catalog", h.ListWorkflowCatalog)
	api.GET("/workflows", h.ListWorkflows)
	api.POST("/workflows", h.SaveWorkflow)
	api.POST("/workflows/import", h.ImportWorkflow)
	api.POST("/workflows/from-baseline", h.CreateWorkflowFromBaseline)
	api.GET("/workflows/:id", h.GetWorkflow)
	api.PUT("/workflows/:id", h.SaveWorkflow)
	api.PATCH("/workflows/:id/home-visibility", h.PatchWorkflowHomeVisibility)
	api.DELETE("/workflows/:id", h.DeleteWorkflow)
	api.GET("/workflows/:id/copy-preview", h.CopyWorkflowPreview)
	api.POST("/workflows/:id/copy", h.CopyWorkflow)
	api.POST("/workflows/:id/publish", h.PublishWorkflow)
	api.GET("/workflows/:id/versions", h.WorkflowVersions)
	api.GET("/workflows/:id/versions/:version/graph", h.WorkflowVersionGraph)
	api.POST("/workflows/:id/versions/:version/restore", h.RestoreWorkflowVersion)
	api.POST("/workflows/:id/runs", h.StartRun)
	plugins.claim(api, http.MethodGet, "/workflows/:id/references/search", h.WorkflowReferenceScope)
	api.GET("/workflows/:id/api-keys", h.ListAPIKeys)
	api.POST("/workflows/:id/api-keys", h.CreateAPIKey)
	api.DELETE("/workflows/:id/api-keys/:keyId", h.RevokeAPIKey)
}

func registerRunRoutes(api *gin.RouterGroup, h *handlers.Handlers, plugins *pluginRoutes) {
	api.GET("/runs", h.ListRuns)
	api.GET("/runs/:id", h.GetRun)
	api.GET("/runs/:id/changes", h.RunWorkspaceChanges)
	api.POST("/runs/:id/changes/refresh", h.RunWorkspaceChanges)
	api.GET("/runs/:id/changes/:snapshotId/files/:fileId", h.RunWorkspaceChanges)
	api.GET("/runs/:id/conversation-chain", h.ConversationChain)
	api.DELETE("/runs/:id", h.DeleteRun)
	api.POST("/runs/:id/cancel", h.CancelRun)
	api.POST("/runs/:id/resume", h.ResumeRun)
	api.PATCH("/runs/:id/priority", h.UpdateRunPriority)
	api.PATCH("/runs/:id/title", h.UpdateRunTitle)
	api.PUT("/runs/:id/keep-alive", h.SetRunKeepAlive)
	api.GET("/runs/:id/variables", h.RunVariables)
	httpapi.RegisterRunArtifacts(api, h.ArtifactRouteConfig())
	api.GET("/runs/:id/logs/export", h.ExportRunLogs)
	api.GET("/runs/:id/llm-transcript", h.RunLlmTranscript)
	api.GET("/runs/:id/nodes/:nodeId/events", h.NodeEvents)
	api.GET("/runs/:id/nodes/:nodeId/dialogue", h.NodeDialogue)
	plugins.claim(api, http.MethodGet, "/runs/:id/nodes/:nodeId/references/search", h.RunNodeReferenceScope)
	api.GET("/runs/:id/nodes/:nodeId/sandbox-log", h.NodeSandboxLog)
	api.GET("/runs/:id/nodes/:nodeId/sandbox", h.RunNodeSandbox)
	api.POST("/runs/:id/nodes/:nodeId/takeover", h.TakeoverNode)
	api.GET("/runs/:id/nodes/:nodeId/preview", h.GetNodePreview)
	api.POST("/runs/:id/nodes/:nodeId/embed-ticket", h.CreateEmbedTicket)
	api.POST("/runs/:id/nodes/:nodeId/preview-share", h.ManageAppPreviewShare)
	api.DELETE("/runs/:id/nodes/:nodeId/preview-share", h.ManageAppPreviewShare)
	api.GET("/runs/:id/nodes/:nodeId/live-sessions", h.LiveSessions)
	api.GET("/runs/:id/nodes/:nodeId/preview-issues", h.ListPreviewIssues)
	api.POST("/runs/:id/nodes/:nodeId/preview-issues", h.CreatePreviewIssue)
	api.DELETE("/runs/:id/nodes/:nodeId/preview-issues/:issueId", h.DeletePreviewIssue)
	api.POST("/runs/:id/nodes/:nodeId/decision", h.ResumeGate)
	api.POST("/runs/:id/nodes/:nodeId/share-link", h.NodeCreateShareLink)
	api.GET("/runs/:id/nodes/:nodeId/share-link", h.NodeGetShareLink)
	api.POST("/runs/:id/nodes/:nodeId/share-link/regen", h.NodeRegenShareLink)
	api.POST("/runs/:id/nodes/:nodeId/share-link/revoke", h.NodeRevokeShareLink)
	api.GET("/runs/:id/nodes/:nodeId/model", h.GetVisitModel)
	api.POST("/runs/:id/nodes/:nodeId/model", h.SetVisitModel)
	api.POST("/runs/:id/nodes/:nodeId/reply", h.NodeReply)
	api.POST("/runs/:id/nodes/:nodeId/cancel", h.NodeCancel)
	api.POST("/runs/:id/nodes/:nodeId/queue/remove", h.NodeQueueRemove)
	api.POST("/runs/:id/nodes/:nodeId/queue/reorder", h.NodeQueueReorder)
	api.POST("/runs/:id/nodes/:nodeId/queue/steer", h.NodeQueueSteer)
	api.GET("/runs/:id/nodes/:nodeId/primary-artifacts", h.ListGatePrimaryArtifacts)
	api.PUT("/runs/:id/nodes/:nodeId/artifacts/:name", h.SaveGateArtifact)
	api.PUT("/runs/:id/nodes/:nodeId/annotation-artifact", h.SaveAnnotationArtifact)
	api.GET("/runs/:id/nodes/:nodeId/context", h.RunInboxContext)
	api.GET("/runs/:id/events", h.RunEvents)
}

func registerCatalogRoutes(api *gin.RouterGroup, h *handlers.Handlers) {
	api.GET("/pending-nodes", h.ListGates)
	httpapi.RegisterArtifactCatalog(api, h.ArtifactRouteConfig())
	api.GET("/blobs/:id", h.GetBlob)
	api.HEAD("/blobs/:id", h.GetBlob)

	api.GET("/agents", h.ListAgents)
	api.POST("/agents", h.CreateAgent)
	api.GET("/agents/:name/export", h.ExportAgent)
	api.POST("/agents/import", h.ImportAgent)
	api.GET("/agents/:name/workspace/revisions", h.ListAgentWorkspaceRevisions)
	api.GET("/agents/:name/workspace/revisions/:sha/diff", h.GetAgentWorkspaceRevisionDiff)
	api.POST("/agents/:name/workspace/revisions/:sha/restore", h.RestoreAgentWorkspaceRevision)
	api.GET("/agents/:name", h.GetAgent)
	api.PUT("/agents/:name", h.SaveAgent)
	api.POST("/agents/:name/rename", h.RenameAgent)
	api.DELETE("/agents/:name", h.DeleteAgent)
}

func registerSandboxRoutes(api *gin.RouterGroup, h *handlers.Handlers) {
	api.GET("/sandboxes", h.ListSandboxes)
	api.GET("/sandboxes/capacity", h.SandboxCapacity)
	api.POST("/sandboxes/cleanup", h.CleanupSandboxes)
	api.GET("/sandboxes/:id", h.GetSandbox)
	api.POST("/sandboxes/:id/stop", h.StopSandbox)
	api.DELETE("/sandboxes/:id", h.DestroySandbox)
	api.GET("/sandboxes/:id/terminal", h.SandboxTerminal)
	api.GET("/sandboxes/:id/log", h.SandboxLog)
	api.GET("/sandboxes/:id/desktop", h.SandboxDesktopStatus)
	api.PUT("/sandboxes/:id/desktop/control", h.SandboxDesktopControl)
}

func registerMCPAndEmbedRoutes(r *gin.Engine, h *handlers.Handlers, plugins *pluginRoutes) {
	// Run-scoped grasp-tool MCP (outside /api): the in-container
	// Cursor agent connects here via host.docker.internal with a per-run
	// Bearer token. Streamable-HTTP over POST; GET/DELETE are no-ops.
	r.POST("/mcp/runs/:runId", h.MCPRPC)
	r.GET("/mcp/runs/:runId", h.MCPRPC)
	r.DELETE("/mcp/runs/:runId", h.MCPRPC)
	r.GET("/mcp/runs/:runId/embed-origin", h.MCPEmbedOrigin)
	r.GET("/mcp/runs/:runId/references/:refId", h.MCPReferenceArtifact)

	// Preview-page chat drawer, artifact modal, and image preview frame (outside /api:
	// no cf_session, which a cross-site iframe never carries). A ticket is redeemed for
	// a run/node-bound bearer that the /public/approvals chat endpoints accept.
	r.GET("/embed/runs/:runId/nodes/:nodeId/chat", h.EmbedChatPage)
	r.GET("/embed/runs/:runId/nodes/:nodeId/shared-chat", h.EmbedChatPage)
	r.GET("/embed/runs/:runId/nodes/:nodeId/artifacts", h.EmbedChatPage)
	r.GET("/embed/runs/:runId/nodes/:nodeId/image", h.EmbedChatPage)
	r.GET("/embed/runs/:runId/nodes/:nodeId/demo", h.EmbedChatPage)
	r.POST("/embed-api/session", h.RedeemEmbedSession)
	r.GET("/embed-api/origin/:runId", h.EmbedTicketOrigin)
	r.GET("/embed-api/solo/:runId/chat", h.SoloEmbedChat)
	soloEmbed := r.Group("/embed-api/solo/:runId", h.AuthorizeSoloEmbed)
	soloEmbed.GET("", h.GetSoloSession)
	soloEmbed.GET("/messages", h.ListSoloMessages)
	soloEmbed.GET("/messages/:messageId/blobs/:blobId", h.SoloEmbedAttachment)
	soloEmbed.GET("/model-catalog", h.SoloEmbedModelCatalog)
	soloEmbed.POST("/model", h.SetSoloSessionModel)
	plugins.claim(soloEmbed, http.MethodGet, "/references/search", h.SoloReferenceScope)
	soloEmbed.PUT("/queue", h.ReorderSoloQueue)
	soloEmbed.DELETE("/queue/:turnId", h.RemoveSoloQueued)
	soloEmbed.POST("/queue/:turnId/steer", h.SteerSoloQueued)
	soloEmbed.GET("/artifacts", h.SoloEmbedArtifacts)
	soloEmbed.POST("/turns", h.StartSoloTurn)
	soloEmbed.POST("/turns/cancel", h.CancelSoloTurn)
	embedVisit := r.Group("/embed-api/runs/:id/nodes/:nodeId", h.AuthorizeEmbedNode)
	embedVisit.GET("/model-catalog", h.EmbedVisitModelCatalog)
	embedVisit.GET("/model", h.GetVisitModel)
	embedVisit.POST("/model", h.SetVisitModel)
	plugins.claim(embedVisit, http.MethodGet, "/references/search", h.RunNodeReferenceScope)
}

func registerInfrastructureRoutes(r *gin.Engine, h *handlers.Handlers) {
	// Loopback-only, token-protected sessions used by `approving doctor
	// --run-demo` to exercise the live MCP HTTP control plane.
	r.POST("/_internal/doctor/artifact-sessions", h.DoctorArtifactSession)
	r.DELETE("/_internal/doctor/artifact-sessions/:id", h.DoctorArtifactSession)
	r.POST("/_internal/doctor/sandboxes", h.DoctorSandbox)
	r.DELETE("/_internal/doctor/sandboxes/:id", h.DoctorSandbox)

	// Pre-start ConfigHome inject for sandbox-gateway (SANDBOX_INJECT). Bearer
	// token is minted at Create; sandboxes fetch before agent/acp-bridge start.
	r.GET("/sandbox-inject/:id", h.SandboxInject)
	r.HEAD("/sandbox-inject/:id", h.SandboxInject)

	// External /v1 API (Bearer workflow API Key, separate from /api Session auth).
	if h.APIKeys != nil {
		v1 := r.Group("/v1")
		v1.Use(apikey.Middleware(h.APIKeys))
		{
			v1.POST("/workflows/:id/runs", h.V1StartRun)
			v1.GET("/runs/:id", h.V1GetRun)
			v1.GET("/runs/:id/artifacts", h.V1RunArtifacts)
			v1.GET("/artifacts/:id/download", h.V1DownloadArtifact)
			v1.POST("/runs/:id/cancel", h.V1CancelRun)
		}
	}
}

func registerSandboxTransportRoutes(r *gin.Engine, h *handlers.Handlers) {
	// Browser reverse-proxy to sandbox consoles (require session when auth enabled).
	sandboxRoutes := r.Group("")
	if h.Auth != nil {
		sandboxRoutes.Use(h.Auth.SandboxRedirectMiddleware())
	}
	sandboxRoutes.Any("/sandbox/:id/*path", h.SandboxProxy)
	sandboxRoutes.Any("/sandbox-bridge/:id/*path", h.SandboxACPProxy)

	// Preview proxy is intentionally outside SandboxRedirectMiddleware: iframe
	// requests cannot carry cf_session; runId+nodeId+port acts as the credential.
	r.Any("/preview/:runId/:nodeId/:port/*path", h.PreviewProxy)

	// Cooperative pick.js for IP-direct iframe preview (public static).
	r.GET("/preview-pick.js", h.PreviewPickScript)
	r.GET("/page-control.js", h.PageControlScript)
	r.GET("/live-overlay.js", h.LiveOverlayScript)

	// The one VNC address of a sandbox desktop (WebSocket): noVNC RFB proxy +
	// CDP Pick/navigate control. App ports are pages on this desktop.
	r.GET("/sandbox-vnc/:sandboxId/ws", h.SandboxVNC)
	// Sound of that desktop (raw PCM over WebSocket), opened next to the VNC socket.
	r.GET("/sandbox-audio/:sandboxId/ws", h.SandboxAudio)
}

func registerPublicApprovalRoutes(r *gin.Engine, h *handlers.Handlers, plugins *pluginRoutes) {
	// Public approval page + API (no session). Security headers + no ACAO.
	pub := r.Group("/public/approvals")
	pub.Use(publicGateMiddleware())
	{
		pub.GET("", h.PublicGateApprovalPage)
		pub.GET("/", h.PublicGateApprovalPage)
		pub.GET("/app", h.PublicGateApprovalPage)
		pub.POST("/app/open", h.PublicAppPreviewOpen)
		pub.POST("/app/session", h.PublicAppPreviewSession)
		pub.GET("/app/model-catalog", h.PublicAppPreviewModelCatalog)
		pub.GET("/app/model", h.PublicAppPreviewModel)
		pub.POST("/app/model", h.PublicAppPreviewModel)
		pub.GET("/app/main-chat", h.PublicAppPreviewMainChat)
		pub.GET("/app/main-events", h.PublicAppPreviewMainEvents)
		plugins.claim(pub, http.MethodGet, "/app/references/search", h.PublicAppPreviewReferenceScope)
		pub.GET("/app/images/:messageId/:index", h.PublicAppPreviewImage)
		pub.POST("/app/main-chat", h.PublicAppPreviewMainChat)
		pub.POST("/app/main-chat/cancel", h.PublicAppPreviewMainCancel)
		pub.GET("/app/guest-chat", h.PublicAppPreviewGuestChat)
		pub.GET("/preview", h.PublicGatePreview)
		pub.GET("/images/:index", h.PublicGateImage)
		pub.GET("/artifacts", h.PublicGateArtifacts)
		pub.GET("/artifacts/:name/content", h.PublicGateArtifactContent)
		pub.GET("/upstream", h.PublicGateUpstream)
		pub.GET("/events", h.PublicGateEvents)
		pub.POST("/preview-ticket", h.PublicPreviewTicket)
		pub.POST("/embed-ticket", h.PublicEmbedTicket)
		pub.GET("/preview-vnc/ws", h.PublicPreviewVNC)
		pub.Any("/preview-api/:ticket/*path", h.PublicPreviewAPIProxy)
		pub.POST("/decide", h.PublicGateDecide)
		pub.POST("/reply", h.PublicGateReply)
		pub.GET("/live-sessions", h.PublicLiveSessions)
		pub.POST("/live-discard-all", h.PublicLiveDiscardAll)
		pub.POST("/cancel", h.PublicGateCancel)
		pub.POST("/queue/remove", h.PublicGateQueueRemove)
		pub.POST("/queue/reorder", h.PublicGateQueueReorder)
		pub.POST("/queue/steer", h.PublicGateQueueSteer)
		pub.OPTIONS("/preview", func(c *gin.Context) { c.Status(http.StatusNoContent) })
		pub.OPTIONS("/images/:index", func(c *gin.Context) { c.Status(http.StatusNoContent) })
		pub.OPTIONS("/artifacts", func(c *gin.Context) { c.Status(http.StatusNoContent) })
		pub.OPTIONS("/artifacts/:name/content", func(c *gin.Context) { c.Status(http.StatusNoContent) })
		pub.OPTIONS("/upstream", func(c *gin.Context) { c.Status(http.StatusNoContent) })
		pub.OPTIONS("/preview-ticket", func(c *gin.Context) { c.Status(http.StatusNoContent) })
		pub.OPTIONS("/embed-ticket", func(c *gin.Context) { c.Status(http.StatusNoContent) })
		pub.OPTIONS("/decide", func(c *gin.Context) { c.Status(http.StatusNoContent) })
		pub.OPTIONS("/reply", func(c *gin.Context) { c.Status(http.StatusNoContent) })
		pub.OPTIONS("/live-sessions", func(c *gin.Context) { c.Status(http.StatusNoContent) })
		pub.OPTIONS("/live-discard-all", func(c *gin.Context) { c.Status(http.StatusNoContent) })
		pub.OPTIONS("/cancel", func(c *gin.Context) { c.Status(http.StatusNoContent) })
		pub.OPTIONS("/queue/remove", func(c *gin.Context) { c.Status(http.StatusNoContent) })
		pub.OPTIONS("/queue/reorder", func(c *gin.Context) { c.Status(http.StatusNoContent) })
		pub.OPTIONS("/queue/steer", func(c *gin.Context) { c.Status(http.StatusNoContent) })
	}
}

// workspaceFramingMeta tells the SPA that a framed workspace page is allowed;
// without it, a framed document renders only preview routes.
const workspaceFramingMeta = `<meta name="grasp-workspace-framing" content="allowed">`

var reWorkspaceHeadOpen = regexp.MustCompile(`(?i)<head[^>]*>`)

func workspaceSPA(frameAncestors []string) gin.HandlerFunc {
	if len(frameAncestors) == 0 {
		return func(c *gin.Context) {
			c.Header("X-Frame-Options", "DENY")
			c.Header("Content-Security-Policy", "frame-ancestors 'none'")
			c.File("./web/dist/index.html")
		}
	}
	policy := "frame-ancestors " + strings.Join(frameAncestors, " ")
	return func(c *gin.Context) {
		c.Header("Content-Security-Policy", policy)
		page, err := os.ReadFile("./web/dist/index.html")
		if err != nil {
			c.File("./web/dist/index.html")
			return
		}
		html := string(page)
		if loc := reWorkspaceHeadOpen.FindStringIndex(html); loc != nil {
			html = html[:loc[1]] + workspaceFramingMeta + html[loc[1]:]
		}
		c.Data(http.StatusOK, "text/html; charset=utf-8", []byte(html))
	}
}

// errorLogger centralizes server-side visibility for failed requests. Handlers
// return errors to the client as JSON but historically logged nothing, so 5xx
// responses left no server trace (there is also no access-log middleware). This
// logs every 5xx as an error and any handler-attached c.Errors, so unexpected
// failures across all handlers are diagnosable in one place without sprinkling
// log calls through every handler. 4xx are intentionally not logged as errors
// (they are client faults) unless a handler explicitly attached a c.Error.
func errorLogger() gin.HandlerFunc {
	return func(c *gin.Context) {
		start := time.Now()
		c.Next()
		status := c.Writer.Status()
		if status < http.StatusInternalServerError && len(c.Errors) == 0 {
			return
		}
		ev := log.Error()
		if status < http.StatusInternalServerError {
			ev = log.Warn()
		}
		ev = ev.
			Str("method", c.Request.Method).
			Str("path", c.Request.URL.Path).
			Int("status", status).
			Str("client_ip", c.ClientIP()).
			Dur("latency", time.Since(start))
		if errs := c.Errors.Errors(); len(errs) > 0 {
			ev = ev.Strs("errors", errs)
		}
		ev.Msg("request failed")
	}
}

func isPublicApprovalPath(p string) bool {
	return strings.HasPrefix(p, "/public/approvals")
}

// Retired share prefix stays out of the SPA shell and out of wildcard CORS,
// so every method including OPTIONS is a plain 404.
func isRetiredPublicGatePath(p string) bool {
	return strings.HasPrefix(p, "/public/gate-approvals")
}

func cors() gin.HandlerFunc {
	return func(c *gin.Context) {
		p := c.Request.URL.Path
		if isPublicApprovalPath(p) || isRetiredPublicGatePath(p) || strings.HasPrefix(p, "/embed-api/") || strings.HasPrefix(p, "/embed/") || strings.HasPrefix(p, "/preview/") {
			c.Next()
			return
		}
		c.Header("Access-Control-Allow-Origin", "*")
		c.Header("Access-Control-Allow-Methods", "GET,POST,PUT,DELETE,OPTIONS")
		c.Header("Access-Control-Allow-Headers", "Content-Type, Authorization")
		if c.Request.Method == "OPTIONS" {
			c.AbortWithStatus(204)
			return
		}
		c.Next()
	}
}

func publicGateMiddleware() gin.HandlerFunc {
	return func(c *gin.Context) {
		c.Header("Cache-Control", "no-store")
		c.Header("Pragma", "no-cache")
		c.Header("Referrer-Policy", "no-referrer")
		c.Header("X-Content-Type-Options", "nosniff")
		// Opaque preview-api reverse-proxy is framed by the public page (same origin).
		// Do not apply DENY / frame-ancestors 'none' on that path.
		if !strings.Contains(c.Request.URL.Path, "/preview-api/") {
			c.Header("X-Frame-Options", "DENY")
			c.Header("Content-Security-Policy", "default-src 'self'; script-src 'self' 'unsafe-inline'; style-src 'self' 'unsafe-inline'; img-src 'self' data:; media-src 'self' data: blob:; font-src 'self'; connect-src 'self'; frame-src 'self' blob:; frame-ancestors 'none'; base-uri 'self'; form-action 'self'")
		}
		c.Writer.Header().Del("Access-Control-Allow-Origin")
		c.Writer.Header().Del("Access-Control-Allow-Methods")
		c.Writer.Header().Del("Access-Control-Allow-Headers")
		if c.Request.Method == http.MethodOptions && !strings.Contains(c.Request.URL.Path, "/preview-api/") {
			c.AbortWithStatus(http.StatusNoContent)
			return
		}
		c.Next()
	}
}

// drainResponse keeps the top-level status and grace period beside the coded error.
type drainResponse struct {
	apperr.Response
	Status                string `json:"status"`
	GraceRemainingSeconds int    `json:"grace_remaining_seconds"`
}

func drainMiddleware(h *handlers.Handlers) gin.HandlerFunc {
	return func(c *gin.Context) {
		if h.Shutdown == nil || !h.Shutdown.IsDraining() {
			c.Next()
			return
		}
		if !isDrainBlocked(c.Request.Method, c.Request.URL.Path) {
			c.Next()
			return
		}
		failure := apperr.New(http.StatusServiceUnavailable, apperr.ServerHalting,
			"the server is shutting down and accepts no new requests", nil)
		c.JSON(failure.Status, drainResponse{
			Response:              failure.Response(lang.FromAcceptLanguage(c.GetHeader("Accept-Language"))),
			Status:                shutdown.StatusShuttingDown,
			GraceRemainingSeconds: h.Shutdown.GraceRemainingSeconds(),
		})
		c.Abort()
	}
}

func isDrainBlocked(method, path string) bool {
	switch method {
	case http.MethodGet, http.MethodHead, http.MethodOptions:
		return false
	}
	if path == "/api/workspace/maintenance" || path == "/api/health" || path == "/api/live" {
		return false
	}
	return strings.HasPrefix(path, "/api/")
}
