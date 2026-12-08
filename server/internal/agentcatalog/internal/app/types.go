package app

import "github.com/cocofhu/grasp/internal/agentcatalog/api"

type (
	Agent                       = api.Agent
	AgentFile                   = api.AgentFile
	AgentIcon                   = api.AgentIcon
	AgentLayout                 = api.AgentLayout
	SharedAgentConfig           = api.SharedAgentConfig
	MCPServer                   = api.MCPServer
	MCPPreset                   = api.MCPPreset
	TeamRoleTemplate            = api.TeamRoleTemplate
	SoloInstructions            = api.SoloInstructions
	VcsCommitMeta               = api.VcsCommitMeta
	VcsPathChange               = api.VcsPathChange
	VcsSource                   = api.VcsSource
	VcsPathOp                   = api.VcsPathOp
	ImportZIPMode               = api.ImportZIPMode
	ImportWorkspaceAgentsMode   = api.ImportWorkspaceAgentsMode
	ImportWorkspaceAgentsResult = api.ImportWorkspaceAgentsResult
)

const (
	ImportZIPCreate                = api.ImportZIPCreate
	ImportZIPOverwrite             = api.ImportZIPOverwrite
	ImportWorkspaceAgentsRename    = api.ImportWorkspaceAgentsRename
	ImportWorkspaceAgentsOverwrite = api.ImportWorkspaceAgentsOverwrite
	VcsSourceSystem                = api.VcsSourceSystem
	VcsSourceStudio                = api.VcsSourceStudio
	VcsSourceRestore               = api.VcsSourceRestore
	VcsSourceUnset                 = api.VcsSourceUnset
	VcsPathOpBaseline              = api.VcsPathOpBaseline
	VcsPathOpRename                = api.VcsPathOpRename
	VcsPathOpRestore               = api.VcsPathOpRestore
	VcsPathOpWrite                 = api.VcsPathOpWrite
	VcsPathOpDelete                = api.VcsPathOpDelete
	OnboardingSoloAgentName        = "Solo"
)
