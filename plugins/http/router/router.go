// Package router wires HTTP routes to handlers.
package router

import (
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/rs/zerolog/log"

	apperr "github.com/cocofhu/grasp/kernel/errors"
	"github.com/cocofhu/grasp/kernel/i18n"
	httpcodes "github.com/cocofhu/grasp/plugins/http/api/errcodes"
	"github.com/cocofhu/grasp/plugins/http/handlers"
	"github.com/cocofhu/grasp/plugins/http/mount"
	auth "github.com/cocofhu/grasp/plugins/identity/accounts/httpapi"
)

// Router uses the typed services from this installation for all requests.
func (inputs RouteInputs) Router(h *handlers.Handlers, trustedProxies []string) http.Handler {
	return h.PreviewRouter(inputs.platform(h, trustedProxies), errorLogger(), gin.CustomRecoveryWithWriter(nil, recordPanic))
}

func (inputs RouteInputs) platform(h *handlers.Handlers, trustedProxies []string) *gin.Engine {
	r := gin.New()
	r.Use(errorLogger(), gin.CustomRecoveryWithWriter(nil, recordPanic))
	r.Use(cors())
	r.NoRoute(func(c *gin.Context) { c.String(http.StatusNotFound, "not found: %s", c.Request.URL.Path) })
	if err := r.SetTrustedProxies(trustedProxies); err != nil {
		_ = r.SetTrustedProxies(nil)
		log.Error().Msg("invalid trusted proxy configuration, forwarded client IP headers disabled")
	}

	groups := mount.Groups{Public: r}
	groups.API, groups.Conversation = registerSessionAPI(r, h)
	registerMCPRoutes(r, h)
	if embedEnabled && h.Embed != nil {
		groups.Drawer = h.Embed
		groups.Embed = r.Group("/embed-api/conversations/:sessionId", h.Embed.Authorize)
		r.GET("/embed-api/conversations/:sessionId/chat", h.Embed.Chat)
	}
	registerInfrastructureRoutes(r, h)
	registerSandboxTransportRoutes(r, h)
	mountRoutes(func(string) mount.Groups { return groups }, h, inputs)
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

const sessionMCP = "/mcp/sessions/:sessionId"

func registerMCPRoutes(r *gin.Engine, h *handlers.Handlers) {
	// Keep the public streamable transport and diagnostic namespaces.
	r.POST(sessionMCP, h.MCPRPC)
	r.GET(sessionMCP, h.MCPRPC)
	r.DELETE(sessionMCP, h.MCPRPC)
}

func registerInfrastructureRoutes(r *gin.Engine, h *handlers.Handlers) {
	// Loopback-only, token-protected sessions used by `grasp doctor
	// --run-demo` to exercise the live MCP HTTP control plane.
	r.POST("/_internal/doctor/sandboxes", h.DoctorSandbox)
	r.DELETE("/_internal/doctor/sandboxes/:id", h.DoctorSandbox)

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

}

func cors() gin.HandlerFunc {
	return func(c *gin.Context) {
		p := c.Request.URL.Path
		// Unknown non-API paths must retain their 404, including preflights.
		unmatched := c.FullPath() == "" && !strings.HasPrefix(p, "/api/") && !strings.HasPrefix(p, "/mcp/")
		if unmatched || strings.HasPrefix(p, "/embed-api/") || strings.HasPrefix(p, "/embed/") || strings.HasPrefix(p, "/preview/") {
			c.Next()
			return
		}
		c.Header("Access-Control-Allow-Origin", "*")
		c.Header("Access-Control-Allow-Methods", "GET,POST,PUT,DELETE,OPTIONS")
		c.Header("Access-Control-Allow-Headers", "Content-Type, Authorization")
		if strings.HasPrefix(p, "/api/") {
			c.Writer.Header().Add("Access-Control-Expose-Headers", "X-Request-ID")
		}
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
		c.Set(apperr.ResponseCodeKey{}, failure.Code)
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
