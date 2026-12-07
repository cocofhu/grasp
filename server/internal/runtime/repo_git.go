package runtime

import (
	"context"
	"strings"

	"github.com/cocofhu/grasp/internal/codehosting"
	hostingapi "github.com/cocofhu/grasp/internal/codehosting/api"
	"github.com/cocofhu/grasp/internal/codehosting/remote"
	"github.com/cocofhu/grasp/internal/envauth"
	"github.com/cocofhu/grasp/internal/models"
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
		credential, err := resolveRepoCredential(repo, id, resolve)
		if err != nil {
			return nil, prompts.NewError(prompts.RuntimeRepoCredentialUnusable, prompts.Args{"Repo": repo.Repo, "Detail": err})
		}
		out = append(out, credential)
	}
	return out, nil
}

// CheckRepoCredential validates a repository's credential against its URL.
func CheckRepoCredential(repoURL, credentialID string, resolve GitCredentialFunc) error {
	_, err := resolveRepoCredential(RepoCredential{URL: repoURL}, strings.TrimSpace(credentialID), resolve)
	return err
}

var (
	ErrRepoCredentialMissing  = prompts.NewError(prompts.RuntimeRepoCredentialMissing, nil)
	ErrRepoCredentialToken    = prompts.NewError(prompts.RuntimeRepoCredentialToken, nil)
	ErrRepoCredentialProtocol = prompts.NewError(prompts.RuntimeRepoCredentialProtocol, nil)
	ErrRepoCredentialHost     = prompts.NewError(prompts.RuntimeRepoCredentialHost, nil)
)

func resolveRepoCredential(repo RepoCredential, id string, resolve GitCredentialFunc) (sandbox.GitCredential, error) {
	var value GitCredentialValue
	ok := false
	if resolve != nil {
		value, ok = resolve(id)
	}
	ssh := strings.TrimSpace(value.EnvKey) == envauth.EnvGitSSHPrivateKey
	provider, hosted := codehosting.Builtins().ForCredentialEnv(value.EnvKey)
	if !ok || strings.TrimSpace(value.Secret) == "" || !ssh && !hosted {
		return sandbox.GitCredential{}, ErrRepoCredentialMissing
	}
	if !ssh && strings.ContainsAny(value.Secret, "\r\n\x00") {
		return sandbox.GitCredential{}, ErrRepoCredentialToken
	}
	scope, err := models.NormalizeGitScope(repo.URL)
	if err != nil || scope == "" || ssh != remote.IsSSHScope(scope) {
		return sandbox.GitCredential{}, ErrRepoCredentialProtocol
	}
	if ssh {
		return sandbox.GitCredential{ID: "repo:" + repo.Repo, Kind: sandbox.RepoCredentialSSH, Scope: scope, Secret: value.Secret, KnownHosts: value.KnownHosts}, nil
	}
	credential, err := provider.MatchRepository(context.Background(), hostingapi.RepositoryCredential{
		Repository: repo.Repo, Origin: value.Host, Scope: scope, Secret: value.Secret, Login: value.Login,
	})
	if err != nil {
		return sandbox.GitCredential{}, ErrRepoCredentialHost
	}
	return credential, nil
}

// IsGitAuthorizationEnvKey identifies global Git authentication, which is
// always excluded from Agent environments in favor of the repositories' file catalog.
func IsGitAuthorizationEnvKey(key string) bool {
	switch strings.TrimSpace(key) {
	case envauth.EnvGitHubToken, envauth.EnvGitLabToken, envauth.EnvGitSSHPrivateKey, envauth.EnvGitSSHKnownHosts,
		"GITHUB_URL", "GITLAB_URL", "GH_TOKEN", "GH_ENTERPRISE_TOKEN", "GITHUB_ENTERPRISE_TOKEN", "GLAB_TOKEN", "GITLAB_ACCESS_TOKEN",
		"GIT_SSH_COMMAND", "GIT_SSH", "SSH_AUTH_SOCK":
		return true
	default:
		return false
	}
}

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
