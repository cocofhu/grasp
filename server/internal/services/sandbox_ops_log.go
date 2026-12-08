package services

import (
	"context"

	sandboxapi "github.com/cocofhu/grasp/internal/sandbox/api"
	"github.com/cocofhu/grasp/internal/sandboxops"
)

// SandboxLogByID prefers the running sandbox's logs, then reads its archive.
func (s *SandboxService) SandboxLogByID(ctx context.Context, id uint) (content string, live bool, err error) {
	return sandboxops.ReadSandboxLog(ctx, id, s, s.mgr)
}

// SandboxViewForRunNode observes the existing node or shared Sandbox record.
func (s *SandboxService) SandboxViewForRunNode(ctx context.Context, runID, nodeID string) (*sandboxapi.View, error) {
	record, err := s.loadRunNodeView(runID, nodeID)
	if err != nil {
		return nil, sandboxapi.ErrSandboxAbsent
	}
	return sandboxops.ObserveRunNode(ctx, record, s.mgr)
}

// NodeSandboxLog prefers the running node's output, then reads its archive.
func (s *SandboxService) NodeSandboxLog(ctx context.Context, runID, nodeID string) (content string, live bool, err error) {
	return sandboxops.ReadNodeSandboxLog(ctx, s.loadRunNodeLog(runID, nodeID), s.mgr)
}
