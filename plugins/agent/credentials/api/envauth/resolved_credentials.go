package envauth

import "github.com/cocofhu/grasp/plugins/code-hosting/api/gitcredential"

// SelectedCredentialFunc resolves an explicit installation credential.
type SelectedCredentialFunc func(credentialID string) (envKey, value string, ok bool)

type GitCredentialValue = gitcredential.GitCredentialValue
type GitCredentialFunc = gitcredential.GitCredentialFunc

// RepositoryLookup reads the current URL and Git identity from the same
// catalog row. The caller can compare the URL to the project's checkout.
type RepositoryLookup func(id string) (url, name, email, credentialID string, ok bool)

// EnvSource identifies which layer supplied a Conversation environment key.
//
//grasp:enum
type EnvSource string

const (
	EnvSourcePlatform   EnvSource = "platform"
	EnvSourceAgent      EnvSource = "agent"
	EnvSourceRepository EnvSource = "repository"
	EnvSourceCredential EnvSource = "credential"
	EnvSourceSystem     EnvSource = "system"
)
