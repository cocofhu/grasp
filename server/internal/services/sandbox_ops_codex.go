package services

import (
	"github.com/cocofhu/grasp/internal/runtime"
	"github.com/cocofhu/grasp/internal/sandboxops"
)

// SetCodexLogins wires the shared Hub into the resident Sandbox operations.
func (s *SandboxService) SetCodexLogins(hub *runtime.CodexLoginHub) {
	s.codex = sandboxops.NewCodexResidents(hub)
}
