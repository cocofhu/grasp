package codehosting

import (
	"context"
	"strings"

	hostingapi "github.com/cocofhu/grasp/internal/codehosting/api"
	"github.com/cocofhu/grasp/internal/codehosting/remote"
	"github.com/cocofhu/grasp/internal/envauth"
	"github.com/cocofhu/grasp/internal/models"
	"github.com/cocofhu/grasp/internal/prompts"
)

// CheckRepoCredential validates a repository's credential against its URL.
func CheckRepoCredential(repoURL, credentialID string, resolve envauth.GitCredentialFunc) error {
	_, err := ResolveRepositoryCredential("", repoURL, strings.TrimSpace(credentialID), resolve)
	return err
}

var (
	ErrRepoCredentialMissing  = prompts.NewError(prompts.RuntimeRepoCredentialMissing, nil)
	ErrRepoCredentialToken    = prompts.NewError(prompts.RuntimeRepoCredentialToken, nil)
	ErrRepoCredentialProtocol = prompts.NewError(prompts.RuntimeRepoCredentialProtocol, nil)
	ErrRepoCredentialHost     = prompts.NewError(prompts.RuntimeRepoCredentialHost, nil)
)

// ResolveRepositoryCredential resolves the authorized Git identity for a single clone.
func ResolveRepositoryCredential(name, repoURL, id string, resolve envauth.GitCredentialFunc) (hostingapi.GitCredential, error) {
	var value envauth.GitCredentialValue
	ok := false
	if resolve != nil {
		value, ok = resolve(id)
	}
	ssh := strings.TrimSpace(value.EnvKey) == envauth.EnvGitSSHPrivateKey
	provider, hosted := Builtins().ForCredentialEnv(value.EnvKey)
	if !ok || strings.TrimSpace(value.Secret) == "" || !ssh && !hosted {
		return hostingapi.GitCredential{}, ErrRepoCredentialMissing
	}
	if !ssh && strings.ContainsAny(value.Secret, "\r\n\x00") {
		return hostingapi.GitCredential{}, ErrRepoCredentialToken
	}
	scope, err := models.NormalizeGitScope(repoURL)
	if err != nil || scope == "" || ssh != remote.IsSSHScope(scope) {
		return hostingapi.GitCredential{}, ErrRepoCredentialProtocol
	}
	if ssh {
		return hostingapi.GitCredential{ID: "repo:" + name, Kind: hostingapi.CredentialSSH, Scope: scope, Secret: value.Secret, KnownHosts: value.KnownHosts}, nil
	}
	credential, err := provider.MatchRepository(context.Background(), hostingapi.RepositoryCredential{
		Repository: name, Origin: value.Host, Scope: scope, Secret: value.Secret, Login: value.Login,
	})
	if err != nil {
		return hostingapi.GitCredential{}, ErrRepoCredentialHost
	}
	return credential, nil
}
