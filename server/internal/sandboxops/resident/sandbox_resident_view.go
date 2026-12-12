package resident

import (
	"strings"

	"github.com/cocofhu/grasp/internal/sandboxops"

	"github.com/cocofhu/grasp/internal/envauth"
)

// PreparedExecution reads the applied route under the resident state lock.
func (s *Service) PreparedExecution(id uint, modelID string) (sandboxops.PreparedExecution, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	live := s.live[id]
	if live == nil || live.prepared == nil {
		return sandboxops.PreparedExecution{}, false
	}
	result := sandboxops.PreparedExecution{Backend: live.prepared.Backend, ModelID: modelID}
	if result.ModelID == "" {
		result.ModelID = strings.TrimSpace(live.prepared.Spec.Env[envauth.EnvACPBridgeModel])
	}
	if live.soloRouteAgent != nil && live.soloRouteAgent.ModelBinding != nil {
		result.ConfigurationID = live.soloRouteAgent.ModelBinding.ConfigurationID
		result.HasConfiguration = true
	}
	return result, true
}

// LiveConfigRoot returns the configuration directory used by the resident.
func (s *Service) LiveConfigRoot(id uint) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	if live := s.live[id]; live != nil && live.sb != nil {
		return live.sb.ConfigRoot
	}
	return ""
}
