package gitlab

import (
	"context"

	"github.com/cocofhu/grasp/plugins/code-hosting/api"
	"github.com/cocofhu/grasp/plugins/code-hosting/api/gitref"
	"github.com/cocofhu/grasp/plugins/code-hosting/remote"
)

type provider struct{}

func New() api.Provider {
	return provider{}
}

func (provider) CredentialOrigin(raw string) (string, error) {
	return gitref.NormalizeGitCredentialHost(string(api.GitLab), raw)
}

func (provider) MatchRepository(_ context.Context, input api.RepositoryCredential) (api.GitCredential, error) {
	scope, err := remote.ScopeForHost(input.Origin, input.Scope)
	if err != nil {
		return api.GitCredential{}, err
	}
	return api.GitCredential{ID: "repo:" + input.Repository, Kind: api.CredentialGitLabHTTPS, Scope: scope, Secret: input.Secret}, nil
}
