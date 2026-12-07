package api

// Repo credential kinds understood by the Agent Git catalog and startup.sh.
const (
	CredentialGitHubHTTPS = "github_https"
	CredentialGitLabHTTPS = "gitlab_https"
	CredentialSSH         = "ssh"
)

// GitCredential is an explicitly selected credential, delivered as root-only
// files. Scope is a host or repository URL; empty uses the provider's default
// host (HTTPS) or the default SSH identity. Input order breaks equal matches.
type GitCredential struct {
	ID         string
	Name       string
	Kind       string
	Scope      string
	Secret     string
	KnownHosts string
	Preferred  bool
	// Login only labels the GitHub CLI account; it is not part of SpecFingerprint.
	Login string
}
