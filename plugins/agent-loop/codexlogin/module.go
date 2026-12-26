// Package codexlogin renews Codex logins and notifies running instances.
package codexlogin

import "github.com/cocofhu/grasp/plugins/agent-loop/codexlogin/internal/app"

type Config = app.CodexLoginManagerConfig
type Module = app.CodexLoginManager

func New(creds app.CredentialLogins, notifier app.LoginNotifier, cfg Config) *Module {
	return app.NewCodexLoginManager(creds, notifier, cfg)
}
