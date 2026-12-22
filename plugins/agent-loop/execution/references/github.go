package references

import (
	"net/http"

	"github.com/cocofhu/grasp/internal/codehosting"
	hostingapi "github.com/cocofhu/grasp/internal/codehosting/api"
	"github.com/cocofhu/grasp/plugins/projects/repositories/api/reporef"
)

// GitHubReferences is the GitHub capability bound to this service's sandbox
// credentials. It follows SetGitHubAPIForTest.
func (s *Service) GitHubReferences() hostingapi.GitHubReferenceAccess {
	return githubReferenceAccess{client: s.githubClient, token: s.token}
}

type githubReferenceAccess struct {
	token  TokenLookup
	client func() hostingapi.GitHubReferences
}

func (a githubReferenceAccess) References() hostingapi.GitHubReferences { return a.client() }

func (a githubReferenceAccess) Token(repos []reporef.SessionRepo, owner, repo string) string {
	if a.token == nil {
		return ""
	}
	return a.token(repos, owner, repo)
}

func (s *Service) githubClient() hostingapi.GitHubReferences {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.github == nil {
		s.github = codehosting.NewPublicGitHubReferences()
	}
	return s.github
}

// SetGitHubAPIForTest points reference lookups at a fake GitHub API.
func (s *Service) SetGitHubAPIForTest(base string, client *http.Client) {
	s.mu.Lock()
	s.github = codehosting.NewGitHubReferences(base, client)
	s.mu.Unlock()
}
