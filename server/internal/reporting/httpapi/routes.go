// Package httpapi serves the platform dashboard, token analytics, and pricing.
package httpapi

import (
	"context"

	"github.com/cocofhu/grasp/internal/apperr"
	"github.com/cocofhu/grasp/internal/reporting"

	"github.com/gin-gonic/gin"
)

// TokenStats reads token usage and manages token pricing.
type TokenStats interface {
	GlobalTokenStats(ctx context.Context, q reporting.GlobalTokenStatsQuery) (reporting.GlobalTokenStatsResult, error)
	SaveTokenPricing(p reporting.TokenPricing) (reporting.TokenPricing, error)
	TokenPricing() reporting.TokenPricing
	TokenUsageEvents(ctx context.Context, q reporting.TokenUsageEventsQuery) (reporting.TokenUsageEventsResult, error)
}

// Dashboard reads the platform status summary.
type Dashboard interface {
	PlatformStatus(ctx context.Context, q reporting.PlatformStatusQuery) (reporting.PlatformStatusMetrics, error)
}

// Config provides the reporting services and the shared HTTP dependencies.
type Config struct {
	Stats                  func() TokenStats
	Dashboard              func() Dashboard
	WorkingWaitingRunCount func() int64
	RequireAdmin           func(*gin.Context) bool
	WriteError             func(*gin.Context, error)
	WriteErrorStatus       func(*gin.Context, int, error)
	WriteCodedError        func(*gin.Context, *apperr.Error, gin.H)
	WorkspaceUnavailable   error
	InvalidBody            error
}

// Register adds the reporting routes to the session group.
func Register(api gin.IRoutes, cfg Config) {
	h := handlers{cfg}
	api.GET("/stats/token", h.globalTokenStats)
	api.GET("/stats/token/events", h.tokenUsageEvents)
	api.GET("/stats/token/pricing", h.tokenPricing)
	api.PUT("/stats/token/pricing", h.updateTokenPricing)
	api.GET("/stats/platform-status", h.platformStatus)
}

type handlers struct{ Config }
