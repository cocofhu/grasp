package soloflow

import (
	"context"
	"os"
	"time"

	"github.com/cocofhu/grasp/internal/lang"
	"github.com/cocofhu/grasp/internal/prompts"
	"github.com/cocofhu/grasp/internal/runtime"
	"github.com/cocofhu/grasp/internal/sandboxgw"
)

// RouteBundle describes one prepared tool environment for an existing resident.
type RouteBundle struct {
	Spec    sandboxgw.Spec
	Servers []sandboxgw.MCPServerSpec
}

// RouteHandoff switches the tool while using the resident owner's original state and locks.
type RouteHandoff struct {
	Next, Previous RouteBundle
	CanRestore     bool
	Language       func() lang.Tag
	Sandbox        func() *sandboxgw.Sandbox

	SwitchTool func(context.Context, *sandboxgw.Sandbox, sandboxgw.Spec, []string) error
	Ready      func(context.Context, *sandboxgw.Sandbox) error
	Connect    func(context.Context, *sandboxgw.Sandbox, []sandboxgw.MCPServerSpec, lang.Tag) (*sandboxgw.ACPClient, error)

	MarkHandoff     func() error
	DetachClient    func() *sandboxgw.ACPClient
	SaveRoute       func() error
	Install         func(*sandboxgw.ACPClient)
	RestoreClient   func(*sandboxgw.ACPClient)
	RememberRestore func() error
	Invalidate      func()
}

// Apply changes the live tool and reconnects it, or restores the previous one.
func (r RouteHandoff) Apply(ctx context.Context) error {
	// The obligation must survive a process exit after the old client is lost.
	if err := r.MarkHandoff(); err != nil {
		_ = os.RemoveAll(r.Next.Spec.ConfigHome)
		return prompts.NewError(prompts.StatusRouteHandoffSaveFailed, prompts.Args{"Detail": err})
	}
	if closing := r.DetachClient(); closing != nil {
		closing.Close()
	}
	acp, err := r.apply(ctx, r.Next, r.Previous)
	if err != nil {
		return r.recover(ctx, routeSwitchFailed, err)
	}
	if err := r.SaveRoute(); err != nil {
		acp.Close()
		return r.recover(ctx, routeSaveFailed, err)
	}
	r.Install(acp)
	return nil
}

func (r RouteHandoff) apply(ctx context.Context, target, old RouteBundle) (*sandboxgw.ACPClient, error) {
	keys := append(sandboxgw.ReprimeEnvKeys(old.Spec), runtime.ModelRoutingEnvKeys()...)
	keys = append(keys, "AGENT_PROVIDER", "CONFIG_ROOT", "CODEX_HOME", runtime.EnvACPBridgeReasoningEffort, runtime.EnvACPBridgeServiceTier)
	if err := r.SwitchTool(ctx, r.Sandbox(), target.Spec, keys); err != nil {
		return nil, err
	}
	if err := r.Ready(ctx, r.Sandbox()); err != nil {
		return nil, err
	}
	acp, err := r.Connect(ctx, r.Sandbox(), target.Servers, r.Language())
	if err != nil {
		return nil, err
	}
	return acp, nil
}

func (r RouteHandoff) recover(ctx context.Context, stage routeFailure, cause error) error {
	if !r.CanRestore {
		r.Invalidate()
		_ = os.RemoveAll(r.Next.Spec.ConfigHome)
		return prompts.NewError(stage.noRollback, prompts.Args{"Detail": cause})
	}

	// A disconnected caller must leave the workspace with a settled route.
	rollbackCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 3*time.Minute)
	restored, rollbackErr := r.apply(rollbackCtx, r.Previous, r.Next)
	cancel()
	r.RestoreClient(restored)
	if rollbackErr == nil {
		rollbackErr = r.RememberRestore()
	}
	_ = os.RemoveAll(r.Next.Spec.ConfigHome)
	if rollbackErr != nil {
		r.Invalidate()
		return prompts.NewError(stage.rollbackFailed, prompts.Args{"Detail": cause})
	}
	return prompts.NewError(stage.restored, prompts.Args{"Detail": cause})
}

type routeFailure struct {
	noRollback     prompts.Key
	rollbackFailed prompts.Key
	restored       prompts.Key
}

var (
	routeSwitchFailed = routeFailure{
		noRollback:     prompts.StatusRouteSwitchNoRollback,
		rollbackFailed: prompts.StatusRouteSwitchRollbackFailed,
		restored:       prompts.StatusRouteSwitchRestored,
	}
	routeSaveFailed = routeFailure{
		noRollback:     prompts.StatusRouteSaveNoRollback,
		rollbackFailed: prompts.StatusRouteSaveRollbackFailed,
		restored:       prompts.StatusRouteSaveRestored,
	}
)
