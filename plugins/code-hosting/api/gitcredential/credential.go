// Package gitcredential describes the selected repository credential.
package gitcredential

const (
	EnvGitHubToken      = "GITHUB_TOKEN"
	EnvGitLabToken      = "GITLAB_TOKEN"
	EnvGitSSHPrivateKey = "GIT_SSH_PRIVATE_KEY"
	EnvGitSSHKnownHosts = "GIT_SSH_KNOWN_HOSTS"
)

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
