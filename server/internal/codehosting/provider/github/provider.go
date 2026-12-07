package github

import (
	"context"
	_ "embed"

	"github.com/cocofhu/grasp/internal/codehosting/api"
	"github.com/cocofhu/grasp/internal/codehosting/remote"
	"github.com/cocofhu/grasp/internal/lang"
	"github.com/cocofhu/grasp/internal/models"
)

//go:embed delivery.zh-CN.txt
var deliveryZH string

//go:embed delivery.en.txt
var deliveryEN string

type provider struct{}

func New() api.Provider {
	return provider{}
}

func (provider) CredentialOrigin(_ context.Context, raw string) (string, error) {
	return models.NormalizeGitCredentialHost(string(api.GitHub), raw)
}

func (provider) MatchRepository(_ context.Context, input api.RepositoryCredential) (api.GitCredential, error) {
	scope, err := remote.ScopeForHost(input.Origin, input.Scope)
	if err != nil {
		return api.GitCredential{}, err
	}
	return api.GitCredential{ID: "repo:" + input.Repository, Kind: api.CredentialGitHubHTTPS, Scope: scope, Secret: input.Secret, Login: input.Login}, nil
}

func (provider) DeliveryInstructions(_ context.Context, language lang.Tag) string {
	if lang.OrDefault(language) == lang.EN {
		return deliveryEN
	}
	return deliveryZH
}
