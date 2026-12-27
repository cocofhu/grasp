package storage

import (
	"context"

	sandboxrecord "github.com/cocofhu/grasp/plugins/sandbox/records/api/record"
)

// ResidentLookup reads the allocation bound to a session. The caller checks the
// project and owner so a foreign allocation stays distinct from a removed one.
type ResidentLookup interface {
	GetContext(ctx context.Context, id uint) (*sandboxrecord.Resident, error)
}

// ExecutionResidents provides the reads and transactional locks needed to
// activate a chat, accept a prompt and reconcile a session after restart.
type ExecutionResidents interface {
	ResidentLookup
	HasResident(id uint) (bool, error)
	LockStartup(ctx context.Context, observed *sandboxrecord.Resident) error
	LockWorkspaceAdmission(ctx context.Context, id uint) error
}
