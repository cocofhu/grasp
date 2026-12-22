package resident

import (
	"github.com/cocofhu/grasp/plugins/sandbox/runtime"
	"github.com/cocofhu/grasp/plugins/sandbox/manager"
)

// SetCodexLogins wires the shared Hub into the resident Sandbox operations.
func (s *Service) SetCodexLogins(hub *runtime.CodexLoginHub) {
	s.chatLogins = sandboxops.NewCodexResidents(hub)
}
