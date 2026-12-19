package session

import (
	"net/http"

	"github.com/cocofhu/grasp/internal/codehosting"
	hostingapi "github.com/cocofhu/grasp/internal/codehosting/api"
	"github.com/cocofhu/grasp/internal/envauth"
	"github.com/cocofhu/grasp/internal/repositories/api/reporef"
	"github.com/cocofhu/grasp/internal/runtime"
	sandbox "github.com/cocofhu/grasp/internal/sandboxgw"
)

// GitHubReferences is the GitHub capability bound to this service's sandbox
// credentials. It follows SetGitHubAPIForTest.
func (s *ConversationService) GitHubReferences() hostingapi.GitHubReferenceAccess {
	access := githubReferenceAccess{client: s.githubClient}
	if s.sbx != nil {
		access.resolve, access.repository = s.sbx.GitCredentialResolver(), s.sbx.RepositoryCommitLookup()
	}
	return access
}

type githubReferenceAccess struct {
	resolve    envauth.GitCredentialFunc
	repository func(id string) (name, email, credentialID string, ok bool)
	client     func() hostingapi.GitHubReferences
}

func (a githubReferenceAccess) References() hostingapi.GitHubReferences { return a.client() }

// Token picks the credential the sandbox's git-credentials helper would use
// for owner/repo among the scope's repositories: an exact repository scope
// beats a host scope; the first equal match wins. A credential that no longer
// resolves is skipped. Empty means anonymous.
func (a githubReferenceAccess) Token(repos []reporef.SessionRepo, owner, repo string) string {
	if a.resolve == nil {
		return ""
	}
	_, repoCreds := runtime.CloneReposWithRepositoryAuth(repos, nil, a.repository)
	var credentials []sandbox.GitCredential
	for _, rc := range repoCreds {
		if resolved, err := runtime.ResolveRepoCredentials([]runtime.RepoCredential{rc}, a.resolve); err == nil {
			credentials = append(credentials, resolved...)
		}
	}
	return hostingapi.PickGitHubToken(credentials, owner, repo)
}

func (s *ConversationService) githubClient() hostingapi.GitHubReferences {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.github == nil {
		s.github = codehosting.NewPublicGitHubReferences()
	}
	return s.github
}

// SetGitHubAPIForTest points reference lookups at a fake GitHub API.
func (s *ConversationService) SetGitHubAPIForTest(base string, client *http.Client) {
	s.mu.Lock()
	s.github = codehosting.NewGitHubReferences(base, client)
	s.mu.Unlock()
}
