package api

import (
	"net/http"

	"sandbox-gateway/internal/config"

	"github.com/gin-gonic/gin"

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
		v1.POST("/sandboxes/:id"+link.StreamSuffix, func(c *gin.Context) {
			c.MustGet(accessKey).(*access).upgraded = h.svc.ServeStream(c.Writer, c.Request, c.Param("id"))
		})
		v1.POST("/sandboxes/:id"+link.ForwardSuffix, func(c *gin.Context) {
			c.MustGet(accessKey).(*access).upgraded = h.svc.ServeForward(c.Writer, c.Request, c.Param("id"))
		})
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
