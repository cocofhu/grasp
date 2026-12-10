package runtime

import (
	"strings"

	"github.com/cocofhu/grasp/internal/codehosting"
	"github.com/cocofhu/grasp/internal/envauth"
	"github.com/cocofhu/grasp/internal/prompts"
	sandbox "github.com/cocofhu/grasp/internal/sandboxgw"
)

// RepoCredential is the authorization a repository grants for its own clone
// URL. An empty CredentialID clones without authorization.
type RepoCredential struct {
	Repo         string
	URL          string
	CredentialID string
}

// ResolveRepoCredentials resolves each repository's credential, scoped to that
// repository's URL. A missing or revoked credential is an error; another
// account is never substituted.
func ResolveRepoCredentials(repos []RepoCredential, resolve GitCredentialFunc) ([]sandbox.GitCredential, error) {
	out := make([]sandbox.GitCredential, 0, len(repos))
	for _, repo := range repos {
		id := strings.TrimSpace(repo.CredentialID)
		if id == "" {
			continue
		}
		credential, err := codehosting.ResolveRepositoryCredential(repo.Repo, repo.URL, id, resolve)
		if err != nil {
			return nil, prompts.NewError(prompts.RuntimeRepoCredentialUnusable, prompts.Args{"Repo": repo.Repo, "Detail": err})
		}
		out = append(out, credential)
	}
	return out, nil
}

// CheckRepoCredential validates a repository's credential against its URL.
func CheckRepoCredential(repoURL, credentialID string, resolve GitCredentialFunc) error {
	return codehosting.CheckRepoCredential(repoURL, credentialID, resolve)
}

var (
	ErrRepoCredentialMissing  = codehosting.ErrRepoCredentialMissing
	ErrRepoCredentialToken    = codehosting.ErrRepoCredentialToken
	ErrRepoCredentialProtocol = codehosting.ErrRepoCredentialProtocol
	ErrRepoCredentialHost     = codehosting.ErrRepoCredentialHost
)

// IsGitAuthorizationEnvKey reports which keys carry global Git authentication.
func IsGitAuthorizationEnvKey(key string) bool { return envauth.IsGitAuthorizationEnvKey(key) }

// StripGitAuthorizationEnv clears all global Git authentication. Repository
// credentials reach the sandbox only through its file catalog.
func StripGitAuthorizationEnv(env, creds map[string]string) {
	for _, values := range []map[string]string{env, creds} {
		for key := range values {
			if IsGitAuthorizationEnvKey(key) {
				delete(values, key)
			}
		}
	}
}
