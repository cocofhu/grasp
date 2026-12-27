package storage

import (
	"context"

	sandboxrecord "github.com/cocofhu/grasp/plugins/sandbox/records/api/record"
)

// ResidentLookup resolves the current allocation for an already identified session.
type ResidentLookup interface {
	GetOwned(ctx context.Context, id uint, owner string) (*sandboxrecord.Resident, error)
}

// ExecutionResidents provides the reads and transactional locks needed to
// activate a chat, accept a prompt and reconcile a session after restart.
type ExecutionResidents interface {
	ResidentLookup
	HasResident(id uint) (bool, error)
	LockStartup(ctx context.Context, observed *sandboxrecord.Resident) error
	LockWorkspaceAdmission(ctx context.Context, id uint) error
}
