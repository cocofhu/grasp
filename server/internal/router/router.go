// Package router wires HTTP routes to handlers.
package router

import (
	"net/http"
	"os"
	"regexp"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/rs/zerolog/log"

	"github.com/cocofhu/grasp/internal/apperr"
	"github.com/cocofhu/grasp/internal/artifact/httpapi"
	audithttp "github.com/cocofhu/grasp/internal/audit/httpapi"
	"github.com/cocofhu/grasp/internal/config"
	credentialhttp "github.com/cocofhu/grasp/internal/credential/httpapi"
	"github.com/cocofhu/grasp/internal/handlers"
	"github.com/cocofhu/grasp/internal/lang"
	modelconfighttp "github.com/cocofhu/grasp/internal/modelconfig/httpapi"
	notificationhttp "github.com/cocofhu/grasp/internal/notification/httpapi"
	reportinghttp "github.com/cocofhu/grasp/internal/reporting/httpapi"
	"github.com/cocofhu/grasp/internal/shutdown"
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
	plugins.requireMounted()

	// SPA fallback: serve index.html for unknown non-API paths so vue-router
	// deep links work; real API/asset/mcp misses still 404.
	r.NoRoute(func(c *gin.Context) {
		p := c.Request.URL.Path
		if strings.HasPrefix(p, "/assets/") ||
			strings.HasPrefix(p, "/fonts/") ||
			strings.HasPrefix(p, "/api/") ||
			strings.HasPrefix(p, "/mcp/") ||
			strings.HasPrefix(p, "/sandbox/") ||
			strings.HasPrefix(p, "/sandbox-bridge/") ||
			strings.HasPrefix(p, "/sandbox-vnc/") ||
			strings.HasPrefix(p, "/sandbox-audio/") ||
			strings.HasPrefix(p, "/preview/") ||
			strings.HasPrefix(p, "/preview-vnc/") ||
			strings.HasPrefix(p, "/embed/") ||
			strings.HasPrefix(p, "/embed-api/") ||
			strings.HasPrefix(p, "/public/") {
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
	registerRepositoryRoutes(api, h)
	registerConversationRoutes(api, h, plugins)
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
	reportinghttp.Register(api, h.ReportingRouteConfig())

	api.GET("/settings", h.GetSettings)
	api.PUT("/settings", h.UpdateSettings)

	notificationhttp.Register(api, h.NotificationRouteConfig())

	api.GET("/ssh-gateway", h.GetSSHGateway)
	api.GET("/me/ssh-keys", h.ListSSHKeys)
	api.POST("/me/ssh-keys", h.AddSSHKey)
	api.DELETE("/me/ssh-keys/:id", h.DeleteSSHKey)

	api.GET("/opencode/providers", h.ListOpenCodeProviders)
	api.GET("/opencode/providers/:provider/models", h.ListOpenCodeProviderModels)
	api.GET("/acp-backends/:backend/models", h.ListCliBackendModels)
}

func registerWorkspaceRoutes(api *gin.RouterGroup, h *handlers.Handlers) {
	api.GET("/installation/maintenance", h.InstallationMaintenance)
	api.POST("/installation/maintenance", h.InstallationMaintenance)
	api.GET("/installation", h.GetInstallation)
	audithttp.Register(api, h.AuditRouteConfig())
	api.PUT("/installation", h.UpdateInstallation)
	api.PATCH("/installation", h.UpdateInstallation)
	api.POST("/installation/bootstrap-onboarding", h.BootstrapOnboarding)
	api.GET("/installation/credentials", h.ListCredentials)
	api.POST("/installation/credentials", h.CreateCredential)
	credentialhttp.RegisterDeviceRoutes(api, h.CredentialDeviceRouteConfig())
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

	api.GET("/agent-teams/templates", h.ListAgentTeamTemplates)
	api.POST("/agent-teams/bootstrap", h.BootstrapAgentTeam)
	api.GET("/agent-teams/bootstrap/:id", h.GetAgentTeamBootstrap)
	api.POST("/agent-teams/bootstrap/:id/retry", h.RetryAgentTeamBootstrap)
}

func registerRepositoryRoutes(api *gin.RouterGroup, h *handlers.Handlers) {
	api.GET("/repositories", h.ListRepositories)
	api.POST("/repositories", h.CreateRepository)
	api.GET("/repositories/:id", h.GetRepository)
	api.PUT("/repositories/:id", h.UpdateRepository)
	api.DELETE("/repositories/:id", h.DeleteRepository)
}

func registerConversationRoutes(api *gin.RouterGroup, h *handlers.Handlers, plugins *pluginRoutes) {
	h.RegisterProjects(api)
	api.GET("/conversations", h.ListConversations)
	api.POST("/conversations", h.CreateConversation)
	plugins.claim(api, http.MethodGet, "/conversations/references/search", h.LaunchReferenceScope)
	session := api.Group("/conversations/:id")
	session.GET("", h.GetConversation)
	session.PATCH("", h.PatchConversation)
	session.DELETE("", h.DeleteConversation)
	session.POST("/close", h.CloseConversation)
	session.POST("/restart", h.RestartConversation)
	session.GET("/messages", h.ListConversationMessages)
	session.GET("/resources", h.GetConversationResources)
	httpapi.RegisterSessionArtifacts(session, h.ArtifactRouteConfig())
	session.GET("/preview", h.GetSessionPreview)
	session.GET("/preview-issues", h.ListPreviewIssues)
	session.POST("/preview-issues", h.CreatePreviewIssue)
	session.DELETE("/preview-issues/:issueId", h.DeletePreviewIssue)
	session.GET("/changes", h.ConversationWorkspaceChanges)
	session.POST("/changes/refresh", h.ConversationWorkspaceChanges)
	session.GET("/changes/:snapshotId/files/:fileId", h.ConversationWorkspaceChanges)
	session.GET("/task-info", h.GetConversationTaskInfo)
	session.POST("/embed-ticket", h.CreateConversationEmbedTicket)
	session.GET("/env", h.GetConversationEnv)
	plugins.claim(session, http.MethodGet, "/references/search", h.ConversationReferenceScope)
	session.POST("/model", h.SetConversationModel)
	session.GET("/receipts/:clientMessageId", h.ConversationReceipt)
	session.POST("/turns", h.StartConversationTurn)
	session.POST("/turns/cancel", h.CancelConversationTurn)
	session.PUT("/queue", h.ReorderConversationQueue)
	session.DELETE("/queue/:turnId", h.RemoveConversationQueued)
	session.POST("/queue/:turnId/steer", h.SteerConversationQueued)
	session.GET("/chat", h.ConversationChat)
}

func registerCatalogRoutes(api *gin.RouterGroup, h *handlers.Handlers) {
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
	sandbox := api.Group("/sandboxes/:id", h.ProjectSandboxAccess)
	sandbox.GET("", h.GetSandbox)
	sandbox.POST("/stop", h.StopSandbox)
	sandbox.POST("/wake", h.WakeSandbox)
	sandbox.PUT("/keep-alive", h.SetSandboxKeepAlive)
	sandbox.GET("/terminal", h.SandboxTerminal)
	sandbox.GET("/log", h.SandboxLog)
	sandbox.GET("/desktop", h.SandboxDesktopStatus)
	sandbox.PUT("/desktop/control", h.SandboxDesktopControl)
	sandbox.GET("/desktop/clipboard", h.SandboxDesktopClipboard)
	sandbox.PUT("/desktop/clipboard", h.SandboxDesktopClipboard)
}

func registerMCPAndEmbedRoutes(r *gin.Engine, h *handlers.Handlers, plugins *pluginRoutes) {
	// Session-scoped grasp-tool MCP (outside /api): the in-container
	// Cursor agent connects here via host.docker.internal with a per-session
	// Bearer token. Streamable-HTTP over POST; GET/DELETE are no-ops.
	r.POST("/mcp/sessions/:sessionId", h.MCPRPC)
	r.GET("/mcp/sessions/:sessionId", h.MCPRPC)
	r.DELETE("/mcp/sessions/:sessionId", h.MCPRPC)
	r.GET("/mcp/sessions/:sessionId/embed-origin", h.MCPEmbedOrigin)
	r.GET("/mcp/sessions/:sessionId/references/:refId", h.MCPReferenceArtifact)

	// Preview-page chat drawer, artifact modal, and image preview frame (outside /api:
	// no cf_session, which a cross-site iframe never carries). The ticket is
	// exchanged for a bearer scoped to the drawer's conversation.
	r.GET("/embed/sessions/:sessionId/chat", h.EmbedChatPage)
	r.GET("/embed/sessions/:sessionId/artifacts", h.EmbedChatPage)
	r.GET("/embed/sessions/:sessionId/image", h.EmbedChatPage)
	r.GET("/embed/sessions/:sessionId/demo", h.EmbedChatPage)
	r.POST("/embed-api/session", h.RedeemEmbedSession)
	r.GET("/embed-api/origin/:sessionId", h.EmbedTicketOrigin)
	r.GET("/embed-api/conversations/:sessionId/chat", h.ConversationEmbedChat)
	conversationEmbed := r.Group("/embed-api/conversations/:sessionId", h.AuthorizeConversationEmbed)
	conversationEmbed.GET("", h.GetConversation)
	conversationEmbed.GET("/messages", h.ListConversationMessages)
	conversationEmbed.GET("/messages/:messageId/blobs/:blobId", h.ConversationEmbedAttachment)
	conversationEmbed.GET("/model-catalog", h.ConversationEmbedModelCatalog)
	conversationEmbed.POST("/model", h.SetConversationModel)
	plugins.claim(conversationEmbed, http.MethodGet, "/references/search", h.ConversationReferenceScope)
	conversationEmbed.PUT("/queue", h.ReorderConversationQueue)
	conversationEmbed.DELETE("/queue/:turnId", h.RemoveConversationQueued)
	conversationEmbed.POST("/queue/:turnId/steer", h.SteerConversationQueued)
	conversationEmbed.GET("/artifacts", h.ConversationEmbedArtifacts)
	conversationEmbed.POST("/turns", h.StartConversationTurn)
	conversationEmbed.POST("/turns/cancel", h.CancelConversationTurn)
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

}

func registerSandboxTransportRoutes(r *gin.Engine, h *handlers.Handlers) {
	// Browser reverse-proxy to the sandbox IDE (require session when auth enabled).
	sandboxRoutes := r.Group("")
	if h.Auth != nil {
		sandboxRoutes.Use(h.Auth.SandboxRedirectMiddleware())
	}
	// Browser proxies serve HTTP requests and WebSocket upgrades. Gin's Any
	// also registers CONNECT, which the reverse proxy cannot tunnel.
	methods := []string{
		http.MethodGet, http.MethodHead, http.MethodPost, http.MethodPut,
		http.MethodPatch, http.MethodDelete, http.MethodOptions, http.MethodTrace,
	}
	sandboxRoutes.Match(methods, "/sandbox/:id/*path", h.ProjectSandboxAccess, h.SandboxProxy)

	// Preview proxy is intentionally outside SandboxRedirectMiddleware: iframe
	// requests cannot carry cf_session; sessionId+port acts as the credential.
	r.Match(methods, "/preview/:sessionId/:port/*path", h.PreviewProxy)

	// Cooperative pick.js for proxied preview (public static).
	r.GET("/preview-pick.js", h.PreviewPickScript)

	// The one VNC address of a sandbox desktop (WebSocket): noVNC RFB proxy +
	// CDP Pick/navigate control. App ports are pages on this desktop.
	r.GET("/sandbox-vnc/:sandboxId/ws", h.ProjectSandboxAccess, h.SandboxVNC)
	// Sound of that desktop (raw PCM over WebSocket), opened next to the VNC socket.
	r.GET("/sandbox-audio/:sandboxId/ws", h.ProjectSandboxAccess, h.SandboxAudio)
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

func cors() gin.HandlerFunc {
	return func(c *gin.Context) {
		p := c.Request.URL.Path
		if strings.HasPrefix(p, "/public/") || strings.HasPrefix(p, "/embed-api/") || strings.HasPrefix(p, "/embed/") || strings.HasPrefix(p, "/preview/") {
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
	if path == "/api/installation/maintenance" || path == "/api/health" || path == "/api/live" {
		return false
	}
	return strings.HasPrefix(path, "/api/")
}
