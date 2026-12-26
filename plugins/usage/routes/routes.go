// Package routes owns the authenticated token usage and pricing endpoints.
package routes

import (
	"github.com/gin-gonic/gin"

	"github.com/cocofhu/grasp/plugins/usage/api/pricing"
	"github.com/cocofhu/grasp/plugins/usage/api/stats"
)

type Groups interface {
	Authenticated() *gin.RouterGroup
}

type Handlers interface {
	RequireAdmin(*gin.Context) bool
	WriteStatsError(*gin.Context, error)
}

type Inputs struct {
	Ledger  stats.Ledger     `cap:"usage.ledger"`
	Pricing pricing.Settings `cap:"identity.pricing"`
}

func Mount(g Groups, host Handlers, in Inputs) {
	api := g.Authenticated().Group("/stats/token")
	if in.Ledger == nil || in.Pricing == nil {
		api.Use(func(c *gin.Context) {
			c.Abort()
			host.WriteStatsError(c, stats.ErrUnavailable)
		})
	}
	h := handlers{host, stats.Service{Ledger: in.Ledger, Pricing: in.Pricing}}
	api.GET("", h.globalTokenStats)
	api.GET("/events", h.tokenUsageEvents)
	api.GET("/pricing", h.tokenPricing)
	api.PUT("/pricing", h.updateTokenPricing)
}

type handlers struct {
	Handlers
	stats.Service
}
