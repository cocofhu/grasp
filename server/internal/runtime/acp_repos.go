package runtime

import (
	"strings"

	hostingapi "github.com/cocofhu/grasp/internal/codehosting/api"
	"github.com/cocofhu/grasp/internal/envauth"
	"github.com/cocofhu/grasp/internal/gateway"
	"github.com/cocofhu/grasp/internal/repositories/api/reporef"
)

// safeRepoName reports whether name is safe to use as a flat workspace subdir
// (<workspace>/<name>/). It rejects empty names, "."/"..", and any name with a
// path separator so a repository directory can never escape the workspace
// root when clones/paths are derived from it; startup.sh applies the same guard.
func safeRepoName(name string) bool {
	name = strings.TrimSpace(name)
	if name == "" || name == "." || name == ".." {
		return false
	}
	return !strings.ContainsAny(name, "/\\")
}

// CloneReposWithRepositoryAuth turns frozen repositories into the ordered clone
// list. A branch override is keyed by directory. The optional repository lookup
// adds the current commit author and credential for each repository.
func CloneReposWithRepositoryAuth(repos []reporef.SessionRepo, branches map[string]string, repository func(string) (name, email, credentialID string, ok bool)) ([]gateway.RepoSpec, []RepoCredential) {
	seen := map[string]bool{}
	var specs []gateway.RepoSpec
	var creds []RepoCredential
	for _, r := range repos {
		name := strings.TrimSpace(r.RepoDirName)
		if name == "" {
			name = reporef.RepoNameFromURL(r.RepoURL)
		}
		repoURL := strings.TrimSpace(r.RepoURL)
		if !safeRepoName(name) || repoURL == "" || seen[name] {
			continue
		}
		seen[name] = true
		spec := gateway.RepoSpec{Name: name, URL: repoURL, Branch: strings.TrimSpace(r.Branch)}
		if b := strings.TrimSpace(branches[name]); b != "" {
			spec.Branch = b
		}
		if repository != nil {
			if author, email, credentialID, ok := repository(r.RepositoryID); ok {
				spec.AuthorName, spec.AuthorEmail = author, email
				if id := strings.TrimSpace(credentialID); id != "" {
					creds = append(creds, RepoCredential{Repo: name, URL: repoURL, CredentialID: id})
				}
			}
		}
		specs = append(specs, spec)
	}
	return specs, creds
}

// GitHubReferenceToken picks the credential the sandbox's git-credentials helper would use
// for owner/repo among the scope's repositories: an exact repository scope
// beats a host scope; the first equal match wins. A credential that no longer
// resolves is skipped. Empty means anonymous.
func GitHubReferenceToken(resolve envauth.GitCredentialFunc, repository func(string) (string, string, string, bool), repos []reporef.SessionRepo, owner, repo string) string {
	if resolve == nil {
		return ""
	}
	_, repoCreds := CloneReposWithRepositoryAuth(repos, nil, repository)
	var credentials []hostingapi.GitCredential
	for _, rc := range repoCreds {
		if resolved, err := ResolveRepoCredentials([]RepoCredential{rc}, resolve); err == nil {
			credentials = append(credentials, resolved...)
		}
	}
	return hostingapi.PickGitHubToken(credentials, owner, repo)
}
