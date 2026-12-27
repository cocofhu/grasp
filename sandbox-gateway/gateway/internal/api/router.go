package api

import (
	"net/http"
	"time"

	"sandbox-gateway/internal/config"

	"github.com/gin-gonic/gin"
	"github.com/rs/zerolog/log"

	"github.com/cocofhu/grasp/link"
)

// NewControlRouter serves lifecycle operations authenticated by the pool key.
// The private stream route accepts only named services on a current binding.
func NewControlRouter(h *Handler, cfg *config.Config) *gin.Engine {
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
		v1.POST("/reservations/close", h.CloseReservation)
		v1.POST("/sandboxes", h.Create)
		v1.GET("/sandboxes", h.List)
		v1.GET("/sandboxes/:id", h.Get)
		v1.POST("/sandboxes/:id"+link.StreamSuffix, func(c *gin.Context) { h.svc.ServeStream(c.Writer, c.Request, c.Param("id")) })
		v1.POST("/sandboxes/:id"+link.ForwardSuffix, func(c *gin.Context) { h.svc.ServeForward(c.Writer, c.Request, c.Param("id")) })
		v1.POST("/sandboxes/:id/start", h.Start)
		v1.POST("/sandboxes/:id/workspace", h.WorkspaceRestore)
		v1.POST("/sandboxes/:id/stop", h.Stop)
		v1.POST("/sandboxes/:id/prepare-stop", h.PrepareFileStop)
		v1.POST("/sandboxes/:id/confirm-stop", h.ConfirmFileStop)
		v1.POST("/sandboxes/:id/reinstall", h.Reinstall)
		v1.DELETE("/sandboxes/:id", h.Destroy)
		v1.GET("/sandboxes/:id/status", h.Status)
		v1.GET("/sandboxes/:id/logs", h.Logs)
		v1.GET("/sandboxes/:id/exit", h.LastExit)
	}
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
