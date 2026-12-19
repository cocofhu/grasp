package resident

import (
	"github.com/cocofhu/grasp/internal/runtime"
	"github.com/cocofhu/grasp/internal/sandboxops"
)

// SetCodexLogins wires the shared Hub into the resident Sandbox operations.
func (s *Service) SetCodexLogins(hub *runtime.CodexLoginHub) {
	s.chatLogins = sandboxops.NewCodexResidents(hub)
}
