package codehosting

import (
	"context"
	"strings"

	"github.com/cocofhu/grasp/internal/prompts"
	"github.com/cocofhu/grasp/plugins/code-hosting/api"
	"github.com/cocofhu/grasp/plugins/code-hosting/api/gitcredential"
	"github.com/cocofhu/grasp/plugins/code-hosting/api/gitref"
	codehostingmsg "github.com/cocofhu/grasp/plugins/code-hosting/messages"
	"github.com/cocofhu/grasp/plugins/code-hosting/remote"
)

// CheckRepoCredential validates a repository's credential against its URL.
func CheckRepoCredential(repoURL, credentialID string, resolve gitcredential.GitCredentialFunc) error {
	_, err := ResolveRepositoryCredential("", repoURL, strings.TrimSpace(credentialID), resolve)
	return err
}

var (
	ErrRepoCredentialMissing  = prompts.NewError(codehostingmsg.RuntimeRepoCredentialMissing, nil)
	ErrRepoCredentialToken    = prompts.NewError(codehostingmsg.RuntimeRepoCredentialToken, nil)
	ErrRepoCredentialProtocol = prompts.NewError(codehostingmsg.RuntimeRepoCredentialProtocol, nil)
	ErrRepoCredentialHost     = prompts.NewError(codehostingmsg.RuntimeRepoCredentialHost, nil)
)

// ResolveRepositoryCredential resolves the authorized Git identity for a single clone.
func ResolveRepositoryCredential(name, repoURL, id string, resolve gitcredential.GitCredentialFunc) (api.GitCredential, error) {
	var value gitcredential.GitCredentialValue
	ok := false
	if resolve != nil {
		value, ok = resolve(id)
	}
	ssh := strings.TrimSpace(value.EnvKey) == gitcredential.EnvGitSSHPrivateKey
	provider, hosted := Builtins().ForCredentialEnv(value.EnvKey)
	if !ok || strings.TrimSpace(value.Secret) == "" || !ssh && !hosted {
		return api.GitCredential{}, ErrRepoCredentialMissing
	}
	if !ssh && strings.ContainsAny(value.Secret, "\r\n\x00") {
		return api.GitCredential{}, ErrRepoCredentialToken
	}
	scope, err := gitref.NormalizeGitScope(repoURL)
	if err != nil || scope == "" || ssh != remote.IsSSHScope(scope) {
		return api.GitCredential{}, ErrRepoCredentialProtocol
	}
	if ssh {
		return api.GitCredential{ID: "repo:" + name, Kind: api.CredentialSSH, Scope: scope, Secret: value.Secret, KnownHosts: value.KnownHosts}, nil
	}
	credential, err := provider.MatchRepository(context.Background(), api.RepositoryCredential{
		Repository: name, Origin: value.Host, Scope: scope, Secret: value.Secret, Login: value.Login,
	})
	if err != nil {
		return api.GitCredential{}, ErrRepoCredentialHost
	}
	return credential, nil
}
