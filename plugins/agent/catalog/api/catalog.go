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
	List() ([]Agent, error)
	Exists(name string) bool
	Create(Agent) (Agent, error)
	SaveStudioAgent(agent Agent, expectedRevision, author, reason string) (string, error)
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

// Provisioning provisions the default Assistant without replacing user edits.
type Provisioning interface {
	Getter
	Save(Agent) error
	List() ([]Agent, error)
	EnsureDefaultAgent(func() Agent) error
}
