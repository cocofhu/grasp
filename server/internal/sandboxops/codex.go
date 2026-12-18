package sandboxops

import (
	"context"
	"fmt"

	"github.com/cocofhu/grasp/internal/modelrouting"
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

func codexLiveAuthPath(backend modelrouting.Backend, configRoot string) string {
	if runtime.NormalizeBackend(string(backend)) != modelrouting.BackendCodex {
		return ""
	}
	return runtime.CodexAuthPath(configRoot)
}

// Install writes the token-free Codex login copy into home.
func (c *CodexResidents) Install(backend modelrouting.Backend, home, body string, env map[string]string) (credentialID, version string, err error) {
	return runtime.InstallCodexLoginCopy(context.Background(), c.hub, backend, home, body, env)
}

// RegisterApplied records the installed copy for pushes from the original Hub.
// An empty version means the sandbox's copy is unknown.
func (c *CodexResidents) register(key string, sb *sandbox.Sandbox, credentialID string, backend modelrouting.Backend, configRoot, version string) {
	path := codexLiveAuthPath(backend, configRoot)
	if credentialID == "" || path == "" || sb == nil {
		c.hub.Unregister(key)
		return
	}
	c.hub.Register(credentialID, key, sb, path, version)
}

// AfterAttach binds a known registration or derives the login for a cold attach.
func (c *CodexResidents) turn(ctx context.Context, key string, send func() (*sandbox.ChatResult, error)) (*sandbox.ChatResult, error) {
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

func liveCodexRefused(result *sandbox.ChatResult, err error) bool {
	errorText, failed := "", false
	if result != nil {
		errorText, failed = result.ErrorText, result.Failed
	}
	return runtime.CodexTurnAuthRejected(err, errorText, failed)
}

func (c *CodexResidents) RegisterChat(id string, sb *sandbox.Sandbox, credentialID string, backend modelrouting.Backend, configRoot, version string) {
	c.register("chat:"+id, sb, credentialID, backend, configRoot, version)
}
func (c *CodexResidents) ForgetChat(id string) { c.hub.Unregister("chat:" + id) }
func (c *CodexResidents) ChatTurn(ctx context.Context, id string, send func() (*sandbox.ChatResult, error)) (*sandbox.ChatResult, error) {
	return c.turn(ctx, "chat:"+id, send)
}
