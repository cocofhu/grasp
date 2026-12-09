package session

import (
	"net/http"
	"sync"

	"github.com/cocofhu/grasp/internal/codehosting"
	hostingapi "github.com/cocofhu/grasp/internal/codehosting/api"
	"github.com/cocofhu/grasp/internal/envauth"
	"github.com/cocofhu/grasp/internal/models"
	"github.com/cocofhu/grasp/internal/runtime"
	sandbox "github.com/cocofhu/grasp/internal/sandboxgw"
)

// ProjectCommitLookup resolves a project's commit identity and credential.
type ProjectCommitLookup = func(id string) (name, email, credentialID string, ok bool)

// NewGitHubReferenceAccess binds @ reference lookups to the git credential a
// sandbox would use for each repository and one shared public client. A nil
// resolver reads anonymously.
func NewGitHubReferenceAccess(resolve envauth.GitCredentialFunc, project ProjectCommitLookup) hostingapi.GitHubReferenceAccess {
	var once sync.Once
	var client hostingapi.GitHubReferences
	return githubReferenceAccess{resolve: resolve, project: project, client: func() hostingapi.GitHubReferences {
		once.Do(func() { client = codehosting.NewPublicGitHubReferences() })
		return client
	}}
}

// GitHubReferences is the GitHub capability bound to this service's sandbox
// credentials. It follows SetGitHubAPIForTest.
func (s *SoloService) GitHubReferences() hostingapi.GitHubReferenceAccess {
	access := githubReferenceAccess{client: s.githubClient}
	if s.sbx != nil {
		access.resolve, access.project = s.sbx.GitCredentialResolver(), s.sbx.ProjectCommitLookup()
	}
	return access
}

type githubReferenceAccess struct {
	resolve envauth.GitCredentialFunc
	project ProjectCommitLookup
	client  func() hostingapi.GitHubReferences
}

func (a githubReferenceAccess) References() hostingapi.GitHubReferences { return a.client() }

// Token picks the credential the sandbox's git-credentials helper would use
// for owner/repo among the scope's repositories: an exact repository scope
// beats a host scope; the first equal match wins. A credential that no longer
// resolves is skipped. Empty means anonymous.
func (a githubReferenceAccess) Token(repos []models.SessionRepo, owner, repo string) string {
	if a.resolve == nil {
		return ""
	}
	_, repoCreds := runtime.CloneReposWithProjectAuth(repos, nil, a.project)
	var credentials []sandbox.GitCredential
	for _, rc := range repoCreds {
		if resolved, err := runtime.ResolveRepoCredentials([]runtime.RepoCredential{rc}, a.resolve); err == nil {
			credentials = append(credentials, resolved...)
		}
	}
	return hostingapi.PickGitHubToken(credentials, owner, repo)
}

func (s *SoloService) githubClient() hostingapi.GitHubReferences {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.github == nil {
		s.github = codehosting.NewPublicGitHubReferences()
	}
	return s.github
}

// SetGitHubAPIForTest points reference lookups at a fake GitHub API.
func (s *SoloService) SetGitHubAPIForTest(base string, client *http.Client) {
	s.mu.Lock()
	s.github = codehosting.NewGitHubReferences(base, client)
	s.mu.Unlock()
}
