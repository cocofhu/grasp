package httpapi

import (
	auditapi "github.com/cocofhu/grasp/internal/audit/api"

	"github.com/gin-gonic/gin"
)

// Config provides the audit service and the shared workspace HTTP policies.
type Config struct {
	Service    func() auditapi.Service
	CanView    func(*gin.Context) bool
	Actor      func(*gin.Context) auditapi.Actor
	Page       func(*gin.Context) (page, size int, ok bool)
	Envelope   func(items any, total, page, size int) gin.H
	WriteError func(*gin.Context, error)
}

// Register adds the workspace's audit routes to the session group.
func Register(api gin.IRoutes, cfg Config) {
	h := handlers{cfg}
	api.GET("/workspace/audit", h.list)
	api.GET("/workspace/audit/facets", h.listFacets)
	api.GET("/workspace/audit/export", h.export)
}

type handlers struct{ Config }
