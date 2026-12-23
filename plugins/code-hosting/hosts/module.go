package codehosting

import (
	"net/http"

	"github.com/cocofhu/grasp/plugins/code-hosting/api"
	"github.com/cocofhu/grasp/plugins/code-hosting/api/gitcredential"
	"github.com/cocofhu/grasp/plugins/code-hosting/api/gitref"
	"github.com/cocofhu/grasp/plugins/code-hosting/provider/github"
	"github.com/cocofhu/grasp/plugins/code-hosting/provider/gitlab"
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
	registry.Register(api.GitHub, github.New(), gitcredential.EnvGitHubToken, "gh")
	registry.Register(api.GitLab, gitlab.New(), gitcredential.EnvGitLabToken, "glab")
	return registry
}

// Builtins exposes the configured code hosts for repository credentials.
func Builtins() api.Providers { return builtins }

// CredentialOrigin applies the selected host's default to an empty value.
// Explicit origins retain the existing generic HTTP(S) validation.
func CredentialOrigin(provider, raw string) (string, error) {
	if host, ok := builtins.ForAlias(provider); ok {
		return host.CredentialOrigin(raw)
	}
	return gitref.NormalizeGitCredentialHost("", raw)
}
