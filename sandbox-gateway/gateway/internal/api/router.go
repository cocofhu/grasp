package api

import (
	"net/http"
	"time"

	"sandbox-gateway/internal/config"

	"github.com/gin-gonic/gin"
	"github.com/rs/zerolog/log"
)

// NewRouter serves the sandbox control plane and an authenticated,
// sandbox-scoped TCP transport for clients outside the provider network.
func NewRouter(h *Handler, cfg *config.Config) *gin.Engine {
	return newRouter(h, cfg, true)
}

// NewControlRouter exposes lifecycle operations on authenticated server streams.
// A Runner does not accept publication or generic data connections.
func NewControlRouter(h *Handler, cfg *config.Config) *gin.Engine {
	return newRouter(h, cfg, false)
}

func newRouter(h *Handler, cfg *config.Config, publish bool) *gin.Engine {
	h.profiles = cfg.EnvironmentProfiles()
	gin.SetMode(gin.ReleaseMode)
	r := gin.New()
	r.Use(requestLogger(), recoverLogger())

	r.GET("/healthz", func(c *gin.Context) {
		c.JSON(http.StatusOK, gin.H{"status": "ok", "driver": cfg.Driver})
	})

	v1 := r.Group("/api/v1")
	v1.Use(APIKeyAuth(cfg.Auth.APIKeys))
	{
		v1.GET("/capabilities", gatewayCapabilities(cfg))
		v1.POST("/sandboxes", h.Create)
		v1.GET("/sandboxes", h.List)
		v1.GET("/sandboxes/:id", h.Get)
		v1.POST("/sandboxes/:id/start", h.Start)
		v1.POST("/sandboxes/:id/stop", h.Stop)
		v1.POST("/sandboxes/:id/reinstall", h.Reinstall)
		v1.DELETE("/sandboxes/:id", h.Destroy)
		v1.GET("/sandboxes/:id/status", h.Status)
		if publish {
			v1.GET("/sandboxes/:id/hosts/:port", h.Host)
			v1.POST("/sandboxes/:id/ports", h.PublishPort)
		}
		v1.GET("/sandboxes/:id/logs", h.Logs)
		v1.GET("/sandboxes/:id/exit", h.LastExit)
	}
	if !publish {
		return r
	}
	v2 := r.Group("/api/v2")
	v2.Use(requireTransportAuth(cfg.Auth.APIKeys), APIKeyAuth(cfg.Auth.APIKeys))
	v2.GET("/info", gatewayInfo(cfg))
	v2.GET("/sandboxes/:id/connect/:port", h.Connect)
	return r
}

// requestLogger emits one JSON access log per request (logging-spec: cost_ms + status).
func requestLogger() gin.HandlerFunc {
	return func(c *gin.Context) {
		start := time.Now()
		c.Next()
		status := c.Writer.Status()
		ev := log.Info()
		switch {
		case status >= 500:
			ev = log.Error()
		case status >= 400:
			ev = log.Warn()
		}
		ev.
			Str("method", c.Request.Method).
			Str("path", c.FullPath()).
			Str("raw_path", c.Request.URL.Path).
			Int("status", status).
			Int64("cost_ms", time.Since(start).Milliseconds()).
			Str("client_ip", c.ClientIP()).
			Int("body_bytes", c.Writer.Size()).
			Msg("http request")
	}
}

func recoverLogger() gin.HandlerFunc {
	return func(c *gin.Context) {
		defer func() {
			if rec := recover(); rec != nil {
				log.Error().
					Interface("panic", rec).
					Str("method", c.Request.Method).
					Str("raw_path", c.Request.URL.Path).
					Msg("http panic recovered")
				c.AbortWithStatusJSON(http.StatusInternalServerError, gin.H{"error": "internal server error"})
			}
		}()
		c.Next()
	}
}
