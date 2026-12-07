package codehosting

import (
	"context"
	"net/http"

	"github.com/cocofhu/grasp/internal/codehosting/api"
	"github.com/cocofhu/grasp/internal/codehosting/provider/github"
	"github.com/cocofhu/grasp/internal/codehosting/provider/gitlab"
	"github.com/cocofhu/grasp/internal/envauth"
	"github.com/cocofhu/grasp/internal/models"
)

// NewPublicGitHubReferences builds the shared client at the public endpoint.
func NewPublicGitHubReferences() api.GitHubReferences {
	return NewGitHubReferences("https://api.github.com", nil)
}

// NewGitHubReferences constructs the same client with a supplied transport.
func NewGitHubReferences(base string, httpClient *http.Client) api.GitHubReferences {
	return github.NewReferenceClient(base, httpClient)
}

var builtins = newRegistry()

func newRegistry() *api.Registry {
	registry := &api.Registry{}
	registry.Register(api.GitHub, github.New(), envauth.EnvGitHubToken, "gh")
	registry.Register(api.GitLab, gitlab.New(), envauth.EnvGitLabToken, "glab")
	return registry
}

// Builtins exposes the configured code hosts for repository and delivery use.
func Builtins() api.Providers { return builtins }

// CredentialOrigin applies the selected host's default to an empty value.
// Explicit origins retain the existing generic HTTP(S) validation.
func CredentialOrigin(ctx context.Context, provider, raw string) (string, error) {
	if host, ok := builtins.ForAlias(provider); ok {
		return host.CredentialOrigin(ctx, raw)
	}
	return models.NormalizeGitCredentialHost("", raw)
}
