package envauth

// SelectedCredentialFunc resolves an explicit installation credential.
type SelectedCredentialFunc func(credentialID string) (envKey, value string, ok bool)

// GitCredentialValue contains the selected secret and its authorized host
// from the same credential.
type GitCredentialValue struct {
	EnvKey string `json:"envKey"`
	Secret string `json:"-"`
	Host   string `json:"host,omitempty"`
	// KnownHosts belongs to the same SSH key row.
	KnownHosts string `json:"-"`
	// Login is the GitHub account recorded at sign-in.
	Login string `json:"login,omitempty"`
}

type GitCredentialFunc func(credentialID string) (GitCredentialValue, bool)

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
