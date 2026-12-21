package sandboxops

import (
	"context"
	"fmt"

	"gorm.io/gorm"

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

// Claim excludes competing retries while a gateway operation is live.
func (a SoloActivity) Claim(ctx context.Context) (func(), error) {
	release, err := a.lock.TryTrack(ctx, a.name)
	if err == nil && release == nil {
		return nil, sandbox.ErrPausePending
	}
	return release, err
}
