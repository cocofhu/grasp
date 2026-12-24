package runtime

import (
	"strings"

	"github.com/cocofhu/grasp/plugins/agent/credentials/api/envauth"
	hostingapi "github.com/cocofhu/grasp/plugins/code-hosting/api"
	"github.com/cocofhu/grasp/plugins/projects/repositories/api/reporef"
	"github.com/cocofhu/grasp/plugins/sandbox/gateway"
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
// list. The optional lookup adds the current author and credential.
func CloneReposWithRepositoryAuth(repos []reporef.SessionRepo, repository envauth.RepositoryLookup) ([]gateway.RepoSpec, []RepoCredential) {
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
		if repository != nil {
			if currentURL, author, email, credentialID, ok := repository(r.RepositoryID); ok && currentURL == repoURL {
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

// RepositoryAccess uses the same current repository bindings as sandbox Git.
// A removed or unresolvable credential cannot supply access to a provider.
func RepositoryAccess(resolve envauth.GitCredentialFunc, repository envauth.RepositoryLookup) hostingapi.RepositoryAccess {
	return hostingapi.NewRepositoryAccess(func(repos []reporef.SessionRepo) []hostingapi.GitCredential {
		if resolve == nil {
			return nil
		}
		_, repoCreds := CloneReposWithRepositoryAuth(repos, repository)
		var credentials []hostingapi.GitCredential
		for _, rc := range repoCreds {
			if resolved, err := ResolveRepoCredentials([]RepoCredential{rc}, resolve); err == nil {
				credentials = append(credentials, resolved...)
			}
		}
		return credentials
	})
}
