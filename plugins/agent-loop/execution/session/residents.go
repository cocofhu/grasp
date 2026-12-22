package session

import (
	"context"

	"github.com/cocofhu/grasp/internal/envauth"
	"github.com/cocofhu/grasp/internal/models"
	"github.com/cocofhu/grasp/internal/worktree/api/capture"
	agentapi "github.com/cocofhu/grasp/plugins/agent/catalog/api"
	"github.com/cocofhu/grasp/plugins/sandbox/gateway"
	sandboxops "github.com/cocofhu/grasp/plugins/sandbox/manager"
	sandboxrecord "github.com/cocofhu/grasp/plugins/sandbox/records/api/record"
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
	RecoveryKindForView(*sandboxrecord.Resident) models.SandboxRecoveryKind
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
	WorkspaceCaptureBinder() capture.BindCapture
	GitCredentialResolver() envauth.GitCredentialFunc
	RepositoryCommitLookup() envauth.RepositoryLookup
}

type conversationResidentChat interface {
	MarkModelActivity(uint)
	TakeSandboxAsks(string) ([]models.ReactQuestion, []models.ReactForm)
}

type conversationResidentModel interface {
	ChatModelSettings(context.Context, uint) (gateway.ChatModelSettings, error)
}
