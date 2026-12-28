package resident

import (
	"context"

	"github.com/cocofhu/grasp/plugins/sandbox/gateway"
	"github.com/cocofhu/grasp/plugins/sandbox/records/api/sandboxstate"
	sandboxrecords "github.com/cocofhu/grasp/plugins/sandbox/records/api/storage"
)

// interactive checks ownership before wake and pins both uses to the handle
// returned under the recovery lock. Only the editor requires IDE support.
func (s *Service) interactive(ctx context.Context, id uint, owner string, requireIDE bool) (*gateway.Sandbox, error) {
	row, err := sandboxrecords.NewRecords(s.db).GetOwned(ctx, id, owner)
	if err != nil || (requireIDE && !row.SupportsIDE) || s.mgr == nil || s.mgr.Gateway() == nil {
		return nil, errSandboxNotReady
	}
	sb, _, err := s.ensureObserved(ctx, row)
	return sb, err
}

// IDEUpstream keeps login and every HTTP upgrade on one authorized launch.
func (s *Service) IDEUpstream(ctx context.Context, id uint, owner string) (gateway.IDEDialer, string, error) {
	sb, err := s.interactive(ctx, id, owner, true)
	if err != nil {
		return nil, "", err
	}
	if sb.IDE == nil {
		return nil, "", errSandboxNotReady
	}
	return sb.IDE, sb.Password, nil
}

// OpenTerminal attaches an interactive PTY shell to a sandbox over SSH.
func (s *Service) OpenTerminal(ctx context.Context, id uint, owner string) (*gateway.SSHTerminal, error) {
	sb, err := s.interactive(ctx, id, owner, false)
	if err != nil {
		return nil, err
	}
	if status := s.mgr.Status(ctx, sb.ID); status != string(sandboxstate.SandboxObservationRunning) {
		return nil, errSandboxNotRunning(status)
	}
	return sb.OpenTerminal(ctx)
}
