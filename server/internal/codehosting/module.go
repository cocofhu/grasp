package codehosting

import (
	"net/http"

	"github.com/cocofhu/grasp/internal/codehosting/api"
	githubref "github.com/cocofhu/grasp/internal/codehosting/provider/github"
)

// NewPublicGitHubReferences builds the shared client at the public endpoint.
func NewPublicGitHubReferences() api.GitHubReferences {
	return NewGitHubReferences("https://api.github.com", nil)
}

// NewGitHubReferences constructs the same client with a supplied transport.
func NewGitHubReferences(base string, httpClient *http.Client) api.GitHubReferences {
	return githubref.NewReferenceClient(base, httpClient)
}
