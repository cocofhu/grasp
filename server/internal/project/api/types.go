// Package api defines the project catalog data and operations used by callers.
package api

import (
	"context"
	"time"

	"github.com/cocofhu/grasp/internal/repository"
)

// Removal executes the complete project removal work unit.
type Removal interface {
	RemoveProject(ctx context.Context, projectID string) error
}

// RowDeletion removes the project row after other owners have cleared references.
type RowDeletion interface {
	DeleteProject(ctx context.Context, projectID string) error
}

// Project is one Git repository shared by Solo sessions and workflows. It owns
// the clone location, the credential that authorizes it and the commit author.
// Other environment still comes from the Agent.
type Project struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
	RepoURL     string `json:"repoUrl"`
	// DefaultBranch is checked out when a session does not pick a branch.
	DefaultBranch string `json:"defaultBranch,omitempty"`
	// RepoDirName is the clone directory under the sandbox workspace.
	RepoDirName string `json:"repoDirName,omitempty"`
	// CredentialID is the Git token or SSH key from workspace credentials that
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

// Input is the create / update shape of a project.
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

// Repositories reads and modifies workspace repositories.
type Repositories interface {
	List() ([]Project, error)
	Get(id string) (*Project, error)
	Create(Input, string) (*Project, error)
	Update(string, Input) (*Project, error)
	Delete(id string) error
	Snapshot([]repository.RepoChoice) ([]repository.SessionRepo, error)
	Touch(id string)
}

// Lookup reads a project by ID and distinguishes a missing row from a failure.
type Lookup interface {
	Lookup(id string) (Project, bool, error)
}

// Existence checks whether a workflow's repository selection still exists.
type Existence interface {
	Exists(id string) (bool, error)
}
