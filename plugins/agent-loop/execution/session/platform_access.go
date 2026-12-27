package session

import (
	"context"

	"gorm.io/gorm"

	turnqueue "github.com/cocofhu/grasp/plugins/conversation/queue"
	"github.com/cocofhu/grasp/plugins/sandbox/gateway"
	"github.com/cocofhu/grasp/plugins/sandbox/records/api/sandboxstate"
	"github.com/cocofhu/grasp/plugins/storage/database"
)

// PlatformAccess binds the operation owner to the current installation. The
// resident name is the pool-qualified instance ID. RuntimeBinding identifies
// the launch across reconnects without disclosing the Runner's machine key.
func (b BindingLookup) PlatformAccess(db *gorm.DB, gw *gateway.GatewayClient) *turnqueue.PlatformAccess {
	return turnqueue.NewPlatformAccess(db, func(ctx context.Context, id, turn, worker string) (turnqueue.PlatformBinding, error) {
		var empty turnqueue.PlatformBinding
		chat, sb := b.lookup(ctx, id, "")
		if gw == nil || sb == nil || chat.ChatID == "" {
			return empty, turnqueue.ErrPlatformAccess
		}
		pool, err := gw.ConnectionID(sb.Name)
		if err != nil || pool == "" {
			return empty, turnqueue.ErrPlatformAccess
		}
		guest, err := gw.Inspect(ctx, sb.Name)
		if err != nil || guest == nil || guest.ID != sb.Name || guest.Status != sandboxstate.SandboxGatewayRunning ||
			!guest.RunnerOnline || guest.RuntimeBinding == "" {
			return empty, turnqueue.ErrPlatformAccess
		}
		// Recheck membership and read grants after the remote observation.
		// A restart or reassignment during inspection invalidates that result.
		live, resident, caps := b.runningAgent(ctx, id)
		if caps == nil || resident == nil || resident.Name != sb.Name || live.SandboxID != chat.SandboxID ||
			live.ChatID != chat.ChatID || live.ChatVersion != chat.ChatVersion || live.AgentName != chat.AgentName ||
			live.UserID != chat.UserID || live.ProjectID != chat.ProjectID {
			return empty, turnqueue.ErrPlatformAccess
		}
		return turnqueue.PlatformBinding{Target: turnqueue.PlatformTarget{
			TenantID: database.TenantID(db), PoolID: pool, InstanceID: sb.Name, Generation: guest.RuntimeBinding, WorkerGeneration: worker,
			SessionID: id, ChatID: chat.ChatID, TurnID: turn, OperationID: gateway.TurnOperation(turn),
		}, Subject: turnqueue.PlatformSubject{
			UserID: chat.UserID, ProjectID: chat.ProjectID, SandboxID: chat.SandboxID,
			AgentName: chat.AgentName, ChatVersion: chat.ChatVersion,
		}, Tools: caps.Clone().Tools}, nil
	})
}
