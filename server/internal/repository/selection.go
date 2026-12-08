// Package repository defines repository choices and frozen clone inputs.
package repository

// RepoChoice picks one repository by project id. An empty Branch keeps the
// repository's default branch.
type RepoChoice struct {
	ProjectID string `json:"projectId"`
	Branch    string `json:"branch,omitempty"`
}

// SessionRepo is one repository frozen into a Solo session or a run at start.
// It is stored inside its owner, not as its own table, and only records what
// to clone. Authorization and commit author are read from the repository again
// on each sandbox start.
type SessionRepo struct {
	Position    int    `json:"position"`
	ProjectID   string `json:"projectId"`
	Name        string `json:"name"`
	RepoURL     string `json:"repoUrl"`
	RepoDirName string `json:"repoDirName"`
	Branch      string `json:"branch,omitempty"`
}
