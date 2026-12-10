// Package previewexpose configures browser preview exposure per gateway.
package previewexpose

import "github.com/cocofhu/grasp/internal/previewexpose/api"

const (
	StrategyAuto      = "auto"
	StrategyDirect    = api.StrategyDirect
	StrategySubdomain = api.StrategySubdomain
	StrategyNone      = api.StrategyNone
)
