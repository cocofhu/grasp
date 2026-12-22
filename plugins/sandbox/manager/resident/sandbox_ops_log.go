package resident

import (
	"context"

	sandboxops "github.com/cocofhu/grasp/plugins/sandbox/manager"
)

// SandboxLogByID prefers the running sandbox's logs, then reads its archive.
func (s *Service) SandboxLogByID(ctx context.Context, id uint) (content string, live bool, err error) {
	return sandboxops.ReadSandboxLog(ctx, id, s, s.mgr)
}
