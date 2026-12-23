// Package messages owns the agent plugin translations.
package messages

import (
	"embed"

	"github.com/cocofhu/grasp/kernel/i18n"
)

//go:embed locales
var files embed.FS

var catalog = i18n.MustLoad(files)

var (
	AgentToolUngrantable                 = catalog.Key("agent.tool_ungrantable")
	CryptoDecryptFailed                  = catalog.Key("crypto.decrypt_failed")
	CryptoSecretsKeyInvalid              = catalog.Key("crypto.secrets_key_invalid")
	CryptoSecretsKeyMissing              = catalog.Key("crypto.secrets_key_missing")
	ErrorsAgentModelConfigurationInvalid = catalog.Key("errors.agent_model_configuration_invalid")
	RuntimeCodexLoginRejected            = catalog.Key("runtime.codex_login_rejected")
)
