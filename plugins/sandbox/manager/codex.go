package sandboxops

import (
	"context"
	"errors"
	"fmt"

	"github.com/cocofhu/grasp/plugins/agent/catalog/api/clicatalog"
	"github.com/cocofhu/grasp/plugins/sandbox/gateway"
	"github.com/cocofhu/grasp/plugins/sandbox/runtime"
)

// CodexResidents connects resident sandbox login copies to the shared Hub.
type CodexResidents struct {
	hub *runtime.CodexLoginHub
}

func NewCodexResidents(hub *runtime.CodexLoginHub) *CodexResidents {
	return &CodexResidents{hub: hub}
}

func codexLiveAuthPath(backend clicatalog.Backend, configRoot string) string {
	if runtime.NormalizeBackend(string(backend)) != clicatalog.BackendCodex {
		return ""
	}
	return runtime.CodexAuthPath(configRoot)
}

// Install writes the token-free Codex login copy into home.
func (c *CodexResidents) Install(backend clicatalog.Backend, home, body string, env map[string]string) (credentialID, version string, err error) {
	return runtime.InstallCodexLoginCopy(context.Background(), c.hub, backend, home, body, env)
}

// register records the installed login for updates from the hub.
// An empty version means the sandbox's copy is unknown.
func (c *CodexResidents) register(key string, sb *gateway.Sandbox, credentialID string, backend clicatalog.Backend, configRoot, version string) {
	path := codexLiveAuthPath(backend, configRoot)
	if credentialID == "" || path == "" || sb == nil {
		c.hub.Unregister(key)
		return
	}
	c.hub.Register(credentialID, key, sb, path, version)
}

// turn aligns the login before sending and retries once after a rejected login.
func (c *CodexResidents) turn(ctx context.Context, key string, send func() (*gateway.ChatResult, error)) (*gateway.ChatResult, error) {
	hub := c.hub
	if !hub.Registered(key) {
		return send()
	}
	if err := hub.BeforeTurn(ctx, key); err != nil {
		return nil, fmt.Errorf("align Codex login before turn: %w", err)
	}
	seenVersion, seenFingerprint := hub.Snapshot(key)
	result, err := send()
	if ctx.Err() != nil || errors.Is(err, gateway.ErrResumePending) || !liveCodexRefused(result, err) {
		return result, err
	}
	if !hub.Recover(ctx, key, seenVersion, seenFingerprint) {
		return result, err
	}
	// A managed receipt already identifies the accepted turn. Refresh
	// credentials for future turns without delivering this prompt again.
	if result != nil && result.OpID != "" {
		return result, err
	}
	retried, retryErr := send()
	return gateway.MergeAttemptUsage(result, retried), retryErr
}

func liveCodexRefused(result *gateway.ChatResult, err error) bool {
	errorText, failed := "", false
	if result != nil {
		errorText, failed = result.ErrorText, result.Failed
	}
	return runtime.CodexTurnAuthRejected(err, errorText, failed)
}

func (c *CodexResidents) RegisterChat(id string, sb *gateway.Sandbox, credentialID string, backend clicatalog.Backend, configRoot, version string) {
	c.register("chat:"+id, sb, credentialID, backend, configRoot, version)
}
func (c *CodexResidents) ForgetChat(id string) { c.hub.Unregister("chat:" + id) }
func (c *CodexResidents) ChatTurn(ctx context.Context, id string, send func() (*gateway.ChatResult, error)) (*gateway.ChatResult, error) {
	return c.turn(ctx, "chat:"+id, send)
}
