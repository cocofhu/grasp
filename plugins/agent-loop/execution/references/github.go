package references

import (
	hostingapi "github.com/cocofhu/grasp/plugins/code-hosting/api"
	"github.com/cocofhu/grasp/plugins/projects/repositories/api/reporef"
)

// GitHubReferences supplies only the credential resolver. The optional
// reference source constructs and owns its HTTP client and cache.
func (s *Service) GitHubReferences() hostingapi.GitHubReferenceAccess {
	return func(repos []reporef.SessionRepo, owner, repo string) string {
		if s.token == nil {
			return ""
		}
		return s.token(repos, owner, repo)
	}
}
