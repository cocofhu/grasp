package resident

import (
	"context"

	captureapi "github.com/cocofhu/grasp/plugins/projects/workspaces/api/changes/capture"
	"github.com/cocofhu/grasp/plugins/sandbox/gateway"
)

// LockRecovery serializes Conversation admission with resident recovery or release.
func (s *Service) LockRecovery(ctx context.Context, id uint) (func(), error) {
	return s.lockSandboxRecovery(ctx, id)
}

// AttachResident returns the existing live guest without waking it.
func (s *Service) AttachResident(ctx context.Context, id uint) (*gateway.Sandbox, error) {
	return s.conversationHandle(ctx, id)
}

func (s *Service) WorkspaceCaptureBinder() captureapi.BindCapture {
	return s.changes.Bind
}

func (s *Service) SetConversationBusyLookup(lookup func(uint) bool) {
	s.conversationBusy = lookup
}
