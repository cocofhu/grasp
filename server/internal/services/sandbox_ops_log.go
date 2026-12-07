package services

import (
	"context"

	"github.com/cocofhu/grasp/internal/sandboxops"
)

// SandboxLogByID prefers the running sandbox's logs, then reads its archive.
func (s *SandboxService) SandboxLogByID(ctx context.Context, id uint) (content string, live bool, err error) {
	return sandboxops.ReadSandboxLog(ctx, id, s, s.mgr)
}
