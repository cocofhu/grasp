// Package agentcatalog assembles the Agent and shared workspace services.
package agentcatalog

import (
	"github.com/cocofhu/grasp/internal/agentcatalog/api"
	"github.com/cocofhu/grasp/internal/agentcatalog/internal/app"
	"github.com/cocofhu/grasp/internal/lang"
	"github.com/cocofhu/grasp/internal/modelrouting"
)

type (
	Options = app.Options
	Service = app.AgentService
	Shared  = app.SharedAgentService
)

const (
	AgentExportSchemaVersion      = app.AgentExportSchemaVersion
	DefaultConfigRoot             = app.DefaultConfigRoot
	DefaultWorkspaceDir           = app.DefaultWorkspaceDir
	GraspToolMCP                  = app.GraspToolMCP
	MCPPresetBrowser              = app.MCPPresetBrowser
	MCPPresetDesktop              = app.MCPPresetDesktop
	MCPPresetGraspTool            = app.MCPPresetGraspTool
	OnboardingSoloAgentName       = app.OnboardingSoloAgentName
	WorkDirName                   = app.WorkDirName
	WorkspaceAgentsBundleMaxBytes = app.WorkspaceAgentsBundleMaxBytes
	AgentZIPMaxRequestBytes       = app.AgentZIPMaxRequestBytes
)

var (
	ErrInvalidAcpBackend        = app.ErrInvalidAcpBackend
	ErrInvalidAgent             = app.ErrInvalidAgent
	ErrInvalidAgentLanguage     = app.ErrInvalidAgentLanguage
	ErrInvalidAgentName         = app.ErrInvalidAgentName
	ErrProtectedOnboardingAgent = app.ErrProtectedOnboardingAgent
	ErrWorkspaceBundleNestedZip = app.ErrWorkspaceBundleNestedZip
	ErrWorkspaceBundleTooLarge  = app.ErrWorkspaceBundleTooLarge
	ErrAgentZIPBudget           = app.ErrAgentZIPBudget
	ErrWorkspaceImportMode      = app.ErrWorkspaceImportMode
)

func New(root string, options Options) *Service {
	return app.New(root, options)
}

func NewShared(root string, resolve func(*modelrouting.Binding) (string, error)) *Shared {
	return app.NewShared(root, resolve)
}

func DefaultSharedAgentRoot(profilesRoot string) string {
	return app.DefaultSharedAgentRoot(profilesRoot)
}

func DefaultConfigRootForBackend(backend modelrouting.Backend) string {
	return app.DefaultConfigRootForBackend(backend)
}

func NormalizeAcpBackend(raw string) modelrouting.Backend { return app.NormalizeAcpBackend(raw) }

func ParseAcpBackend(raw string) (modelrouting.Backend, error) { return app.ParseAcpBackend(raw) }

func DefaultPlatformMCP() []api.MCPServer { return app.DefaultPlatformMCP() }

func ExtendOverlay(shared api.SharedAgentConfig, agent api.Agent) api.Agent {
	return app.ExtendOverlay(shared, agent)
}

func NormalizeAndValidateAgentName(raw string) (string, error) {
	return app.NormalizeAndValidateAgentName(raw)
}

func RejectEmojiIdentity(raw []byte) error { return app.RejectEmojiIdentity(raw) }

func RejectUnknownIconFields(raw []byte) error { return app.RejectUnknownIconFields(raw) }

func ValidateAgentIcon(icon *api.AgentIcon) error { return app.ValidateAgentIcon(icon) }

func IsProtectedOnboardingAgentName(name string) bool {
	return app.IsProtectedOnboardingAgentName(name)
}

func CanonicalOnboardingNames(language lang.Tag) []string {
	return app.CanonicalOnboardingNames(language)
}

func AllCreateTemplates() []api.TeamRoleTemplate { return app.AllCreateTemplates() }

func TeamRoleByID(id string) (api.TeamRoleTemplate, bool) { return app.TeamRoleByID(id) }

func ApplyCreateTemplate(id string, agent *api.Agent) error {
	return app.ApplyCreateTemplate(id, agent)
}

func LoadTeamAgentTemplate(name string, language lang.Tag) (api.Agent, error) {
	return app.LoadTeamAgentTemplate(name, language)
}

func DefaultWorkflowSource() ([]byte, error) { return app.DefaultWorkflowSource() }

func MCPPresets() []api.MCPPreset { return app.MCPPresets() }

func MCPPresetServer(id string) (api.MCPServer, bool) { return app.MCPPresetServer(id) }

func TeamTemplates() []api.TeamRoleTemplate { return app.TeamTemplates() }
