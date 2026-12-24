// Package api defines the repository catalog data and operations used by callers.
package api

import (
	"context"
	"time"

	"github.com/cocofhu/grasp/plugins/projects/repositories/api/reporef"
)

// Lifecycle serializes catalog deletion with publication of project references.
type Lifecycle interface {
	RemoveRepository(ctx context.Context, repositoryID, user string) error
	PublishReferences(ctx context.Context, ids []string, publish func(context.Context) error) error
}

// Rows participates in the application transaction through the context.
type Rows interface {
	LockRepositories(ctx context.Context, ids []string) error
	DeleteRepository(ctx context.Context, repositoryID string) error
}

// Repository is one Git repository shared by project workspaces. It owns
// the clone location, the credential that authorizes it and the commit author.
// Other environment still comes from the Agent.
type Repository struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
	RepoURL     string `json:"repoUrl"`
	// DefaultBranch is checked out when a session does not pick a branch.
	DefaultBranch string `json:"defaultBranch,omitempty"`
	// RepoDirName is the clone directory under the sandbox workspace.
	RepoDirName string `json:"repoDirName,omitempty"`
	// CredentialID is the Git token or SSH key from installation credentials that
	// authorizes this repository only; empty clones without authorization.
	CredentialID string `json:"credentialId,omitempty"`
	// CommitName / CommitEmail are the author for commits in this repository;
	// empty fields keep the sandbox default.
	CommitName  string     `json:"commitName,omitempty"`
	CommitEmail string     `json:"commitEmail,omitempty"`
	CreatedBy   string     `json:"createdBy,omitempty"`
	LastUsedAt  *time.Time `json:"lastUsedAt,omitempty"`
	CreatedAt   time.Time  `json:"createdAt"`
	UpdatedAt   time.Time  `json:"updatedAt"`
}

// Input is the create / update shape of a repository.
type Input struct {
	Name          string `json:"name"`
	Description   string `json:"description"`
	RepoURL       string `json:"repoUrl"`
	DefaultBranch string `json:"defaultBranch"`
	RepoDirName   string `json:"repoDirName"`
	CredentialID  string `json:"credentialId"`
	CommitName    string `json:"commitName"`
	CommitEmail   string `json:"commitEmail"`
}

// Repositories reads and modifies the repository catalog.
type Repositories interface {
	List() ([]Repository, error)
	Get(id string) (*Repository, error)
	Create(Input, string) (*Repository, error)
	Update(string, Input) (*Repository, error)
	Delete(ctx context.Context, id, user string) error
	Snapshot([]reporef.RepoChoice) ([]reporef.SessionRepo, error)
	Touch(id string)
}

// Lookup reads a repository by ID and distinguishes a missing row from a failure.
type Lookup interface {
	Lookup(id string) (Repository, bool, error)
}

// Existence checks whether a repository selection still exists.
type Existence interface {
	Exists(id string) (bool, error)
}
