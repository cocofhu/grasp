package session

import (
	"context"

	agentapi "github.com/cocofhu/grasp/plugins/agent/catalog/api"
	"github.com/cocofhu/grasp/plugins/agent/credentials/api/envauth"
	captureapi "github.com/cocofhu/grasp/plugins/projects/workspaces/api/changes/capture"
	"github.com/cocofhu/grasp/plugins/sandbox/gateway"
	sandboxops "github.com/cocofhu/grasp/plugins/sandbox/manager"
	sandboxrecord "github.com/cocofhu/grasp/plugins/sandbox/records/api/record"
	"github.com/cocofhu/grasp/plugins/sandbox/records/api/sandboxstate"
)

// ConversationResidents are the shared Sandbox operations used by a Conversation.
type ConversationResidents interface {
	conversationResidentLookup
	conversationResidentLifecycle
	conversationResidentHooks
	conversationResidentWorkspace
	conversationResidentChat
	conversationResidentModel
}

type conversationResidentLookup interface {
	WorkspaceDir() string
	Get(uint) (*sandboxrecord.Resident, error)
	GetView(context.Context, uint) (*sandboxops.ResidentView, error)
	EffectiveAgent(agentapi.Agent) agentapi.Agent
	RecoveryKindForView(*sandboxrecord.Resident) sandboxstate.SandboxRecoveryKind
	ExternalSessions(uint) int
	WaitReady(context.Context, uint, func(string)) error
}

type conversationResidentLifecycle interface {
	Wake(context.Context, uint) error
	LockRecovery(context.Context, uint) (func(), error)
	AttachResident(context.Context, uint) (*gateway.Sandbox, error)
}

type conversationResidentHooks interface {
	SetConversationBusyLookup(func(uint) bool)
	SetConversationSandboxDestroyHook(func(uint))
	SetConversationSandboxRecoveredHook(func(uint))
	SetConversationSandboxPausedHook(func(uint))
}

type conversationResidentWorkspace interface {
	WorkspaceCaptureBinder() captureapi.BindCapture
	GitCredentialResolver() envauth.GitCredentialFunc
	RepositoryCommitLookup() envauth.RepositoryLookup
}

type conversationResidentChat interface {
	MarkModelActivity(uint)
}

type conversationResidentModel interface {
	ChatModelSettings(context.Context, uint) (gateway.ChatModelSettings, error)
}
