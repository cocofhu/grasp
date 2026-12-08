package store

import "time"

// Project is one Git repository shared by Solo sessions and workflows. It owns
// the clone location, the credential that authorizes it and the commit author.
// Other environment still comes from the Agent.
type Project struct {
	ID          string `gorm:"primaryKey" json:"id"`
	Name        string `gorm:"size:191;uniqueIndex" json:"name"`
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
