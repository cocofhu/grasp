// Package reporef defines repository choices and frozen clone inputs.
package reporef

import "github.com/cocofhu/grasp/plugins/code-hosting/api/gitref"

// RepoChoice selects a repository. An empty Branch follows the remote HEAD.
type RepoChoice struct {
	RepositoryID string `json:"repositoryId"`
	Branch       string `json:"branch,omitempty"`
}

// SessionRepo is the immutable checkout descriptor passed to a code host.
type SessionRepo = gitref.SessionRepo
