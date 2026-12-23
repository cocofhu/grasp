// Package messages owns the code-hosting plugin translations.
package messages

import (
	"embed"

	"github.com/cocofhu/grasp/internal/prompts"
)

//go:embed locales
var files embed.FS

var catalog = prompts.MustLoad(files)

var (
	RuntimeRepoCredentialHost     = catalog.Key("runtime.repo_credential_host")
	RuntimeRepoCredentialMissing  = catalog.Key("runtime.repo_credential_missing")
	RuntimeRepoCredentialProtocol = catalog.Key("runtime.repo_credential_protocol")
	RuntimeRepoCredentialToken    = catalog.Key("runtime.repo_credential_token")
)
