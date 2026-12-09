package api

import "context"

// SoloRouteWriter persists the resident side of a Solo model route switch.
type SoloRouteWriter interface {
	SaveSoloRoute(ctx context.Context, sandboxID uint, modelFingerprint, host string, port int) error
}
