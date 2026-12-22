// Package codexlogin owns renewal and delivery of Codex logins to live sandboxes.
package codexlogin

import "github.com/cocofhu/grasp/plugins/agent-loop/codexlogin/internal/app"

type Config = app.CodexLoginManagerConfig
type Module = app.CodexLoginManager

func New(creds app.CredentialLogins, hub app.SandboxLogins, cfg Config) *Module {
	return app.NewCodexLoginManager(creds, hub, cfg)
}
