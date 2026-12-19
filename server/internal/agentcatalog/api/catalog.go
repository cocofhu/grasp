package api

import (
	"io"

	"github.com/cocofhu/grasp/internal/lang"
)

// Getter looks up an Agent definition by name.
type Getter interface {
	Get(name string) (Agent, bool)
}

// Builtins describes the read-only role packs shipped with the server.
type Builtins interface {
	TeamTemplates() []TeamRoleTemplate
	AllCreateTemplates() []TeamRoleTemplate
	TeamRoleByID(id string) (TeamRoleTemplate, bool)
	LoadTeamAgentTemplate(name string, language lang.Tag) (Agent, error)
	ApplyCreateTemplate(id string, agent *Agent) error
	CanonicalOnboardingNames(language lang.Tag) []string
	IsProtectedOnboardingAgentName(name string) bool
}

// Profiles is the Agent definition port used by the Studio API.
type Profiles interface {
	Builtins() Builtins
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
	Save(SharedAgentConfig) error
}

// RuntimeProfiles supplies the same effective configuration and files to each launch.
type RuntimeProfiles interface {
	Getter
	Effective(Agent) Agent
	WorkDir(name string) string
	SharedWorkDir() string
}

// Provisioning supplies the built-in roles and persists the selected profiles.
type Provisioning interface {
	Getter
	Save(Agent) error
	List() []Agent
	WorkDir(name string) string
	EnsureDefaultAgent(DefaultAgentInstructions, []DefaultAgentInstructions, func() Agent) (bool, error)
	Builtins() Builtins
}
