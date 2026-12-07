package sandboxops

import (
	"context"
	"fmt"

	"github.com/cocofhu/grasp/internal/modelrouting"
	"github.com/cocofhu/grasp/internal/models"
	"github.com/cocofhu/grasp/internal/runtime"
	sandbox "github.com/cocofhu/grasp/internal/sandboxgw"
)

// CodexResidents connects resident sandbox login copies to the shared Hub.
type CodexResidents struct {
	hub *runtime.CodexLoginHub
}

func NewCodexResidents(hub *runtime.CodexLoginHub) *CodexResidents {
	return &CodexResidents{hub: hub}
}

func liveCodexKey(id uint) string { return fmt.Sprintf("sandbox:%d", id) }

func codexLiveAuthPath(backend models.AcpBackend, configRoot string) string {
	if runtime.NormalizeBackend(string(backend)) != models.AcpBackendCodex {
		return ""
	}
	return runtime.CodexAuthPath(configRoot)
}

// Install writes the token-free Codex login copy into home.
func (c *CodexResidents) Install(backend models.AcpBackend, home, body string, env map[string]string) (credentialID, version string, err error) {
	return runtime.InstallCodexLoginCopy(context.Background(), c.hub, backend, home, body, env)
}

// RegisterApplied records the installed copy for pushes from the original Hub.
// An empty version means the sandbox's copy is unknown.
func (c *CodexResidents) RegisterApplied(id uint, sb *sandbox.Sandbox, credentialID string, backend models.AcpBackend, configRoot, version string) {
	key := liveCodexKey(id)
	path := codexLiveAuthPath(backend, configRoot)
	if credentialID == "" || path == "" || sb == nil {
		c.hub.Unregister(key)
		return
	}
	c.hub.Register(credentialID, key, sb, path, version)
}

// AfterAttach binds a known registration or derives the login for a cold attach.
func (c *CodexResidents) AfterAttach(id uint, sb *sandbox.Sandbox, backend models.AcpBackend, configRoot string, binding *modelrouting.Binding, resolve func(string, *modelrouting.Binding) (modelrouting.Resolved, error)) {
	key := liveCodexKey(id)
	if c.hub.Registered(key) {
		c.hub.Bind(key, sb)
		return
	}
	backend = runtime.NormalizeBackend(string(backend))
	credentialID := runtime.CodexLoginCredentialForBinding(backend, binding, resolve)
	c.RegisterApplied(id, sb, credentialID, backend, configRoot, "")
}

// Turn aligns the login and retries a turn once after a login refusal.
func (c *CodexResidents) Turn(ctx context.Context, id uint, send func() (*sandbox.ChatResult, error)) (*sandbox.ChatResult, error) {
	key := liveCodexKey(id)
	hub := c.hub
	if !hub.Registered(key) {
		return send()
	}
	if err := hub.BeforeTurn(ctx, key); err != nil {
		return nil, fmt.Errorf("align Codex login before turn: %w", err)
	}
	seenVersion, seenAccess := hub.Snapshot(key)
	result, err := send()
	if ctx.Err() != nil || !liveCodexRefused(result, err) {
		return result, err
	}
	if !hub.Recover(ctx, key, seenVersion, seenAccess) {
		return result, err
	}
	retried, retryErr := send()
	return sandbox.MergeAttemptUsage(result, retried), retryErr
}

func (c *CodexResidents) Forget(id uint) {
	c.hub.Unregister(liveCodexKey(id))
}

func liveCodexRefused(result *sandbox.ChatResult, err error) bool {
	errorText, failed := "", false
	if result != nil {
		errorText, failed = result.ErrorText, result.Failed
	}
	return runtime.CodexTurnAuthRejected(err, errorText, failed)
}
