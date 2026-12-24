package api

import (
	"io"
)

// Getter looks up an Agent definition by name.
type Getter interface {
	Get(name string) (Agent, bool)
}

// Profiles is the Agent definition port used by the Studio API.
type Profiles interface {
	Lookup(name string) (Agent, bool, error)
	Getter
	List() ([]Agent, error)
	Effective(Agent) Agent
	Exists(name string) bool
	Create(Agent) (Agent, error)
	Save(Agent) error
	Delete(name string) error
	Rename(old, name string) error
}

// Workspace handles ZIP exchange and the Git revisions for Agent files.
type Workspace interface {
	ExportZIP(name string) ([]byte, error)
	ImportZIPReader(archive io.ReaderAt, size int64, targetName string, mode ImportZIPMode) (Agent, error)
	ExportInstallationAgentsZIP() ([]byte, error)
	ImportInstallationAgentsZIP(raw []byte, mode ImportInstallationAgentsMode) (ImportInstallationAgentsResult, error)
	ListRevisions(agent string, limit int) ([]VcsCommitMeta, error)
	DiffRevision(agent, sha string) (string, error)
	RestoreWorkspaceVcs(agent, sha, author, reason string) (string, error)
	SaveAgentWithVcs(agent Agent, author, reason string, recordVcs bool) ([]string, error)
}

// SharedSettings reads and replaces the installation's Agent defaults.
type SharedSettings interface {
	Get() SharedAgentConfig
	Load() (SharedAgentConfig, error)
	Save(SharedAgentConfig) error
}

// RuntimeProfiles supplies the same effective configuration and files to each launch.
type RuntimeProfiles interface {
	Getter
	Effective(Agent) Agent
	WorkDir(name string) string
	SharedWorkDir() string
}

// Provisioning provisions the default Assistant without replacing user edits.
type Provisioning interface {
	Getter
	Save(Agent) error
	List() ([]Agent, error)
	WorkDir(name string) string
	EnsureDefaultAgent(func() Agent) error
}
