package services

import (
	"net/http"

	"github.com/cocofhu/grasp/internal/codehosting"
	hostingapi "github.com/cocofhu/grasp/internal/codehosting/api"
	"github.com/cocofhu/grasp/internal/lang"
	"github.com/cocofhu/grasp/internal/models"
	"github.com/cocofhu/grasp/internal/prompts"
	refapi "github.com/cocofhu/grasp/internal/reference/api"
	"github.com/cocofhu/grasp/internal/runtime"
	sandbox "github.com/cocofhu/grasp/internal/sandboxgw"
)

type githubRepo = hostingapi.GitHubRepository
type githubTarget = hostingapi.GitHubTarget
type githubItem = hostingapi.GitHubItem

// githubToken picks the credential the sandbox's git-credentials helper would
// use for owner/repo among the scope's repositories: an exact repository scope
// beats a host scope; the first equal match wins. A credential that no longer
// resolves is skipped. Empty means anonymous.
func (s *SoloService) githubToken(repos []models.SessionRepo, owner, repo string) string {
	if s.sbx == nil || s.sbx.gitCredential == nil {
		return ""
	}
	_, repoCreds := runtime.CloneReposWithProjectAuth(repos, nil, s.sbx.project)
	var credentials []sandbox.GitCredential
	for _, rc := range repoCreds {
		if resolved, err := runtime.ResolveRepoCredentials([]runtime.RepoCredential{rc}, s.sbx.gitCredential); err == nil {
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

func renderGitHubReference(l lang.Tag, ref models.MessageReference) string {
	presentation := refapi.GitHubPresentationFor(ref.Kind)
	label := presentation.Label
	commands := refapi.GitHubCommands(l, ref)
	if ref.Access == models.ReferenceAccessDenied {
		warning := prompts.Text(l, prompts.ReferenceGitHubDenied, prompts.Args{"Label": label, "Target": ref.Target, "Error": githubDeniedReason(l, ref.Error)})
		if presentation.Discussion {
			return warning + prompts.Text(l, prompts.ReferenceGitHubTryPublic, prompts.Args{"Commands": commands})
		}
		return warning
	}
	return prompts.Text(l, prompts.ReferenceGitHubEntry, prompts.Args{"Label": label, "Target": ref.Target, "Title": ref.Title, "URL": ref.URL, "Commands": commands})
}

// githubDeniedReason renders the denial code a reference stores. References
// pinned before codes were stored keep their message, which passes through.
func githubDeniedReason(l lang.Tag, reason string) string {
	switch reason {
	case string(githubErrNotFound):
		return prompts.Text(l, prompts.ReferenceGitHubReasonNotFound, nil)
	case string(githubErrUnauthorized):
		return prompts.Text(l, prompts.ReferenceGitHubReasonUnauthorized, nil)
	case string(githubErrForbidden):
		return prompts.Text(l, prompts.ReferenceGitHubReasonForbidden, nil)
	default:
		return reason
	}
}
