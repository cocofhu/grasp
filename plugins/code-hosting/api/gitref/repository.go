package gitref

// SessionRepo is one repository frozen into a conversation when it starts.
// It is stored inside its owner, not as its own table, and only records what
// to clone. Authorization and commit author are read from the repository again
// on each sandbox start.
type SessionRepo struct {
	Position     int    `json:"position"`
	RepositoryID string `json:"repositoryId"`
	Name         string `json:"name"`
	RepoURL      string `json:"repoUrl"`
	RepoDirName  string `json:"repoDirName"`
	Branch       string `json:"branch,omitempty"`
}
