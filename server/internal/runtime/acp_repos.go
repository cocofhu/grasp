package runtime

import (
	"strings"

	"github.com/cocofhu/grasp/internal/models"
	sandbox "github.com/cocofhu/grasp/internal/sandboxgw"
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

// CloneReposWithProjectAuth turns frozen repositories into the ordered clone
// list. A branch override is keyed by directory. The optional project lookup
// adds the current commit author and credential for each repository.
func CloneReposWithProjectAuth(repos []models.SessionRepo, branches map[string]string, project func(string) (name, email, credentialID string, ok bool)) ([]sandbox.RepoSpec, []RepoCredential) {
	seen := map[string]bool{}
	var specs []sandbox.RepoSpec
	var creds []RepoCredential
	for _, r := range repos {
		name := strings.TrimSpace(r.RepoDirName)
		if name == "" {
			name = sandbox.RepoNameFromURL(r.RepoURL)
		}
		repoURL := strings.TrimSpace(r.RepoURL)
		if !safeRepoName(name) || repoURL == "" || seen[name] {
			continue
		}
		seen[name] = true
		spec := sandbox.RepoSpec{Name: name, URL: repoURL, Branch: strings.TrimSpace(r.Branch)}
		if b := strings.TrimSpace(branches[name]); b != "" {
			spec.Branch = b
		}
		if project != nil {
			if author, email, credentialID, ok := project(r.ProjectID); ok {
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
