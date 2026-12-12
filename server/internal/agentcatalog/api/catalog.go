package api

import "io"

// Getter looks up an Agent definition by name.
type Getter interface {
	Get(name string) (Agent, bool)
}

// Profiles is the Agent definition port used by the Studio API.
type Profiles interface {
	Getter
	List() []Agent
	Effective(Agent) Agent
	Exists(name string) bool
	Save(Agent) error
	Delete(name string) error
	Rename(old, name string) error
}

// Workspace handles ZIP exchange and the Git revisions for Agent files.
type Workspace interface {
	ExportZIP(name string) ([]byte, error)
	ImportZIPReader(archive io.ReaderAt, size int64, targetName string, mode ImportZIPMode) (Agent, error)
	ExportWorkspaceAgentsZIP() ([]byte, error)
	ImportWorkspaceAgentsZIP(raw []byte, mode ImportWorkspaceAgentsMode) (ImportWorkspaceAgentsResult, error)
	ListRevisions(agent string, limit int) ([]VcsCommitMeta, error)
	DiffRevision(agent, sha string) (string, error)
	RestoreWorkspaceVcs(agent, sha, author, reason string) (string, error)
	SaveAgentWithVcs(agent Agent, author, reason string, recordVcs bool) ([]string, error)
}

// SharedSettings reads and replaces the workspace's Agent defaults.
type SharedSettings interface {
	Get() SharedAgentConfig
	Save(SharedAgentConfig) error
}
