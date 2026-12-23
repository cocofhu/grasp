// Package router wires HTTP routes to handlers.
package router

import (
	"net/http"
	"strings"
	"time"

	auth "github.com/cocofhu/grasp/plugins/identity/accounts/httpapi"

	"github.com/gin-gonic/gin"
	"github.com/rs/zerolog/log"

	apperr "github.com/cocofhu/grasp/kernel/errors"
	"github.com/cocofhu/grasp/kernel/i18n"

	httpcodes "github.com/cocofhu/grasp/plugins/http/api/errcodes"
	"github.com/cocofhu/grasp/plugins/http/handlers"
	"github.com/cocofhu/grasp/plugins/http/mount"
)

// New builds the platform gin engine with all routes registered, behind the
// preview host split: preview hosts are a separate trust boundary.
func New(h *handlers.Handlers, trustedProxies []string) http.Handler {
	return RouteInputs{}.Router(h, trustedProxies)
}

// Router uses the typed services from this installation for all requests.
func (inputs RouteInputs) Router(h *handlers.Handlers, trustedProxies []string) http.Handler {
	return h.PreviewExposeRouter(inputs.platform(h, trustedProxies))
}

func (inputs RouteInputs) platform(h *handlers.Handlers, trustedProxies []string) *gin.Engine {
	r := gin.New()
	r.Use(gin.Recovery())
	r.Use(errorLogger())
	r.Use(cors())
	r.NoRoute(func(c *gin.Context) { c.String(http.StatusNotFound, "not found: %s", c.Request.URL.Path) })
	if err := r.SetTrustedProxies(trustedProxies); err != nil {
		_ = r.SetTrustedProxies(nil)
		log.Error().Msg("invalid trusted proxy configuration, forwarded client IP headers disabled")
	}

	groups := mount.Groups{Public: r}
	groups.API, groups.Conversation = registerSessionAPI(r, h)
	groups.Embed = registerMCPAndEmbedRoutes(r, h)
	registerInfrastructureRoutes(r, h)
	registerSandboxTransportRoutes(r, h)
	mountRoutes(groups, h, inputs)
	return r
}

func registerSessionAPI(r *gin.Engine, h *handlers.Handlers) (*gin.RouterGroup, *gin.RouterGroup) {
	api := r.Group("/api")
	api.Use(drainMiddleware(h))
	if h.Auth != nil {
		api.Use(h.Auth.APIMiddleware())
	}
	auth.RegisterAccounts(api, h.Auth)
	api.GET("/health", h.Health)
	api.GET("/live", h.Live)
	api.GET("/installation/maintenance", h.InstallationMaintenance)
	api.POST("/installation/maintenance", h.InstallationMaintenance)
	api.GET("/blobs/:id", h.GetBlob)
	api.HEAD("/blobs/:id", h.GetBlob)
	return api, api.Group("/conversations/:id")
}

func registerMCPAndEmbedRoutes(r *gin.Engine, h *handlers.Handlers) *gin.RouterGroup {
	// Session-scoped grasp-tool MCP (outside /api): the in-container
	// Cursor agent connects here via host.docker.internal with a per-session
	// Bearer token. Streamable-HTTP over POST; GET/DELETE are no-ops.
	r.POST("/mcp/sessions/:sessionId", h.MCPRPC)
	r.GET("/mcp/sessions/:sessionId", h.MCPRPC)
	r.DELETE("/mcp/sessions/:sessionId", h.MCPRPC)
	r.GET("/mcp/sessions/:sessionId/embed-origin", h.MCPEmbedOrigin)

	// Preview-page chat drawer, artifact modal, and image preview frame (outside /api:
	// no cf_session, which a cross-site iframe never carries). The ticket is
	// exchanged for a bearer scoped to the drawer's conversation.
	r.GET("/embed/sessions/:sessionId/chat", h.EmbedChatPage)
	r.GET("/embed/sessions/:sessionId/image", h.EmbedChatPage)
	r.GET("/embed/sessions/:sessionId/demo", h.EmbedChatPage)
	r.POST("/embed-api/session", h.RedeemEmbedSession)
	r.GET("/embed-api/origin/:sessionId", h.EmbedTicketOrigin)
	r.GET("/embed-api/conversations/:sessionId/chat", h.ConversationEmbedChat)
	conversationEmbed := r.Group("/embed-api/conversations/:sessionId", h.AuthorizeConversationEmbed)

	return conversationEmbed
}

func registerInfrastructureRoutes(r *gin.Engine, h *handlers.Handlers) {
	// Loopback-only, token-protected sessions used by `grasp doctor
	// --run-demo` to exercise the live MCP HTTP control plane.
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

	// The one VNC address of a sandbox desktop (WebSocket): noVNC RFB proxy +
	// CDP Pick/navigate control. App ports are pages on this desktop.
	r.GET("/sandbox-vnc/:sandboxId/ws", h.ProjectSandboxAccess, h.SandboxVNC)
	// Sound of that desktop (raw PCM over WebSocket), opened next to the VNC socket.
	r.GET("/sandbox-audio/:sandboxId/ws", h.ProjectSandboxAccess, h.SandboxAudio)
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
		failure := apperr.New(http.StatusServiceUnavailable, httpcodes.ServerHalting,
			"the server is shutting down and accepts no new requests", nil)
		c.JSON(failure.Status, drainResponse{
			Response:              failure.Response(i18n.FromAcceptLanguage(c.GetHeader("Accept-Language"))),
			Status:                string(handlers.ServerProbeStatusShuttingDown),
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
