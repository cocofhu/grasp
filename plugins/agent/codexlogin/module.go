// Package codexlogin renews Codex logins and notifies running instances.
package codexlogin

import (
	"github.com/cocofhu/grasp/plugins/agent/codexlogin/internal/app"
	"github.com/cocofhu/grasp/plugins/agent/settings"
)

type Module = app.CodexLoginManager
type LoginNotifier = app.LoginNotifier

func New(creds app.CredentialLogins, cfg settings.CodexLoginConfig) *Module {
	return app.NewCodexLoginManager(creds, cfg)
}
