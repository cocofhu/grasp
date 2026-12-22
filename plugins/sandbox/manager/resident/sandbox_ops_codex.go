package resident

import (
	sandboxops "github.com/cocofhu/grasp/plugins/sandbox/manager"
	"github.com/cocofhu/grasp/plugins/sandbox/runtime"
)

// SetCodexLogins wires the shared Hub into the resident Sandbox operations.
func (s *Service) SetCodexLogins(hub *runtime.CodexLoginHub) {
	s.chatLogins = sandboxops.NewCodexResidents(hub)
}
