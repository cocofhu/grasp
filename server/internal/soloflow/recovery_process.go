package soloflow

import (
	"context"

	"github.com/cocofhu/grasp/internal/shutdown"
)

type residentRecovery interface {
	RecoverSoloSandboxes(context.Context)
	RunSoloRecovery(context.Context, func())
}

// RecoveryProcess restores resident Solo sessions and keeps checking their guests.
type RecoveryProcess struct {
	residents residentRecovery
	restore   func()
	loop      shutdown.Loop
}

func NewRecoveryProcess(residents residentRecovery, restore func()) *RecoveryProcess {
	return &RecoveryProcess{residents: residents, restore: restore}
}

func (p *RecoveryProcess) Start(ctx context.Context) {
	p.loop.Start(ctx, func(ctx context.Context) {
		p.residents.RecoverSoloSandboxes(ctx)
		if ctx.Err() == nil {
			p.restore()
		}
		p.residents.RunSoloRecovery(ctx, p.restore)
	})
}

func (p *RecoveryProcess) Stop() { p.loop.Stop() }
