package httpapi

import (
	"github.com/gin-gonic/gin"

	auditapi "github.com/cocofhu/grasp/plugins/identity/audit/api"
)

// Config provides the audit service and the shared installation HTTP policies.
type Config struct {
	Service    func() auditapi.Service
	CanView    func(*gin.Context) bool
	Actor      func(*gin.Context) auditapi.Actor
	Page       func(*gin.Context) (page, size int, ok bool)
	Envelope   func(items any, total, page, size int) gin.H
	WriteError func(*gin.Context, error)
}

// Register adds the installation's audit routes to the session group.
func Register(api gin.IRoutes, cfg Config) {
	h := handlers{cfg}
	api.GET("/installation/audit", h.list)
	api.GET("/installation/audit/facets", h.listFacets)
	api.GET("/installation/audit/export", h.export)
}

type handlers struct{ Config }
