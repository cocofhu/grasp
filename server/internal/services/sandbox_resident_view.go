package services

import (
	"strings"

	"github.com/cocofhu/grasp/internal/clicatalog"
	"github.com/cocofhu/grasp/internal/envauth"
)

// PreparedExecution is the resident's applied Agent route.
type PreparedExecution struct {
	Backend          clicatalog.Backend
	ModelID          string
	ConfigurationID  string
	HasConfiguration bool
}

// PreparedExecution reads the applied route under the resident state lock.
func (s *SandboxService) PreparedExecution(id uint, modelID string) (PreparedExecution, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	live := s.live[id]
	if live == nil || live.prepared == nil {
		return PreparedExecution{}, false
	}
	result := PreparedExecution{Backend: live.prepared.backend, ModelID: modelID}
	if result.ModelID == "" {
		result.ModelID = strings.TrimSpace(live.prepared.spec.Env[envauth.EnvACPBridgeModel])
	}
	if live.soloRouteAgent != nil && live.soloRouteAgent.ModelBinding != nil {
		result.ConfigurationID = live.soloRouteAgent.ModelBinding.ConfigurationID
		result.HasConfiguration = true
	}
	return result, true
}

// LiveConfigRoot returns the configuration directory used by the resident.
func (s *SandboxService) LiveConfigRoot(id uint) string {
	_, root := s.guestLiveConfig(id)
	return root
}
