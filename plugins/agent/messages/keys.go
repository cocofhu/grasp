// Package messages owns the agent plugin translations.
package messages

import (
	"embed"

	"github.com/cocofhu/grasp/internal/prompts"
)

//go:embed locales
var files embed.FS

var catalog = prompts.MustLoad(files)

var (
	AgentToolUngrantable                 = catalog.Key("agent.tool_ungrantable")
	CryptoDecryptFailed                  = catalog.Key("crypto.decrypt_failed")
	CryptoSecretsKeyInvalid              = catalog.Key("crypto.secrets_key_invalid")
	CryptoSecretsKeyMissing              = catalog.Key("crypto.secrets_key_missing")
	ErrorsAgentModelConfigurationInvalid = catalog.Key("errors.agent_model_configuration_invalid")
	RuntimeCodexLoginRejected            = catalog.Key("runtime.codex_login_rejected")
)
