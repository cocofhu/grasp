package sandboxops

import (
	"context"
	"fmt"

	"gorm.io/gorm"

	sandboxapi "github.com/cocofhu/grasp/internal/sandbox/api"
	sandbox "github.com/cocofhu/grasp/internal/sandboxgw"
	"github.com/cocofhu/grasp/internal/workspace"
)

// SoloActivity is scoped to one attempt. A workflow can have several
// concurrent openers, each of which releases only its own registration.
type SoloActivity struct {
	lock *workspace.SandboxCapacityLock
	name string
}

func SoloRestart(db *gorm.DB, session string, generation int) SoloActivity {
	return SoloActivity{workspace.NewSandboxCapacityLock(db), fmt.Sprintf("restart.%s.%d", session, generation)}
}

func SoloLaunch(db *gorm.DB, name string) SoloActivity {
	return SoloActivity{workspace.NewSandboxCapacityLock(db), "launch." + name}
}

func (a SoloActivity) Track(ctx context.Context) (func(), error) {
	return a.lock.Track(ctx, a.name)
}

func (a SoloActivity) Active(ctx context.Context) (bool, error) {
	return a.lock.Active(ctx, a.name)
}

// A worker registers before publishing starting. Its callbacks can outlive
// the gateway transition and a subsequent stop of the same sandbox.
func SoloResume(db *gorm.DB, id uint) SoloActivity {
	return SoloActivity{workspace.NewSandboxCapacityLock(db), fmt.Sprintf("resume.%d", id)}
}

func SoloTransition(db *gorm.DB, id uint) SoloActivity {
	return SoloActivity{workspace.NewSandboxCapacityLock(db), fmt.Sprintf("transition.%d", id)}
}

// TrackWorker keeps the registration alive independently of the HTTP request.
func (a SoloActivity) TrackWorker(ctx context.Context) (context.Context, func(), error) {
	return a.lock.TrackWorker(ctx, a.name)
}

// Claim excludes competing retries while a gateway operation is live.
func (a SoloActivity) Claim(ctx context.Context) (context.Context, func(), error) {
	owned, release, err := a.lock.TryTrack(ctx, a.name)
	if err == nil && release == nil {
		return nil, nil, sandbox.ErrPausePending
	}
	return owned, release, err
}

// CheckSoloActivity verifies all enclosing registrations before a worker
// mutates a guest or reports its result. Non-Solo callers have no registration.
func CheckSoloActivity(ctx context.Context) error {
	if err := workspace.CheckSandboxActivity(ctx); err != nil {
		return fmt.Errorf("%w: %w", sandboxapi.ErrRestoreClaimLost, err)
	}
	return nil
}
