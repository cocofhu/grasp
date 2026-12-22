package conversationops

import (
	"context"

	"github.com/cocofhu/grasp/internal/shutdown"
)

type residentRecovery interface {
	RecoverProjectSandboxes(context.Context)
	RunProjectRecovery(context.Context, func())
}

// RecoveryProcess restores resident Conversations and keeps checking their guests.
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
		p.residents.RecoverProjectSandboxes(ctx)
		if ctx.Err() == nil {
			p.restore()
		}
		p.residents.RunProjectRecovery(ctx, p.restore)
	})
}

func (p *RecoveryProcess) Stop() { p.loop.Stop() }

// Close waits for background work to release its resources.
func (p *RecoveryProcess) Close(ctx context.Context) error { return p.loop.Close(ctx) }
