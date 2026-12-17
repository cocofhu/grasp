package api

import "context"

// SoloAgentRoute describes the resident changes made when its Agent switches.
type SoloAgentRoute struct {
	From, To                         string
	ModelFingerprint, GitFingerprint string
	Host                             string
	Port                             int
}

// SoloRouteWriter persists changes to a live resident's route.
type SoloRouteWriter interface {
	SaveSoloRoute(ctx context.Context, sandboxID uint, modelFingerprint, host string, port int) error
	SaveSoloAgentRoute(ctx context.Context, sandboxID uint, change SoloAgentRoute) error
}
