package services

import (
	"net/http"
	"net/url"
	"strings"

	"github.com/cocofhu/grasp/internal/codehosting"
	hostingapi "github.com/cocofhu/grasp/internal/codehosting/api"
	"github.com/cocofhu/grasp/internal/lang"
	"github.com/cocofhu/grasp/internal/models"
	"github.com/cocofhu/grasp/internal/prompts"
	refapi "github.com/cocofhu/grasp/internal/reference/api"
	"github.com/cocofhu/grasp/internal/runtime"
	"github.com/cocofhu/grasp/internal/sandbox"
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
	_, repoCreds := s.sbx.repoGit(repos)
	var credentials []sandbox.GitCredential
	for _, rc := range repoCreds {
		if resolved, err := runtime.ResolveRepoCredentials([]runtime.RepoCredential{rc}, s.sbx.gitCredential); err == nil {
			credentials = append(credentials, resolved...)
		}
	}
	return pickGitHubToken(credentials, owner, repo)
}

func pickGitHubToken(credentials []sandbox.GitCredential, owner, repo string) string {
	hostToken := ""
	for _, c := range credentials {
		if c.Kind != sandbox.RepoCredentialGitHubHTTPS {
			continue
		}
		host, path := githubScope(c.Scope)
		if host != "github.com" {
			continue
		}
		if path == "" {
			if hostToken == "" {
				hostToken = c.Secret
			}
			continue
		}
		if strings.EqualFold(path, owner+"/"+repo) {
			return c.Secret
		}
	}
	return hostToken
}

func githubScope(scope string) (host, path string) {
	scope = strings.TrimSpace(scope)
	if scope == "" {
		return "github.com", ""
	}
	if !strings.Contains(scope, "://") {
		return strings.ToLower(scope), ""
	}
	u, err := url.Parse(scope)
	if err != nil {
		return "", ""
	}
	return strings.ToLower(u.Host), strings.TrimSuffix(strings.Trim(u.Path, "/"), ".git")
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

func githubReferenceCommands(l lang.Tag, ref models.MessageReference) string {
	t, ok := hostingapi.ParseGitHubTarget(ref.Target, nil)
	if !ok {
		return ""
	}
	repo := t.Owner + "/" + t.Repo
	presentation := refapi.GitHubPresentationFor(ref.Kind)
	if presentation.Discussion {
		return githubDiscussionCommand(t)
	}
	target := prompts.Args{"Number": t.Number, "Repo": repo}
	return prompts.Text(l, presentation.Commands, target)
}

func renderGitHubReference(l lang.Tag, ref models.MessageReference) string {
	presentation := refapi.GitHubPresentationFor(ref.Kind)
	label := presentation.Label
	commands := githubReferenceCommands(l, ref)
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

func githubReferenceHint(l lang.Tag, ref models.MessageReference) string {
	commands := prompts.Args{"Commands": githubReferenceCommands(l, ref)}
	return prompts.Text(l, refapi.GitHubPresentationFor(ref.Kind).Hint, commands)
}

func githubDiscussionCommand(t githubTarget) string {
	return `python3 "${GRASP_RUNTIME_ROOT:-/opt/grasp-runtime}/current/scripts/read-github-discussion.py" ` + t.URL(models.ReferenceKindGitHubDiscussion)
}
