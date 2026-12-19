package session

import (
	"context"

	agentapi "github.com/cocofhu/grasp/internal/agentcatalog/api"
	"github.com/cocofhu/grasp/internal/envauth"
	"github.com/cocofhu/grasp/internal/models"
	sandboxrecord "github.com/cocofhu/grasp/internal/sandbox/api/record"
	sandbox "github.com/cocofhu/grasp/internal/sandboxgw"
	"github.com/cocofhu/grasp/internal/sandboxops"
	changes "github.com/cocofhu/grasp/internal/workspacechanges/api/capture"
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
	GetView(context.Context, uint) (*sandboxops.SandboxView, error)
	EffectiveAgent(agentapi.Agent) agentapi.Agent
	RecoveryKindForView(*sandboxrecord.Resident) models.SandboxRecoveryKind
	ExternalSessions(uint) int
	WaitReady(context.Context, uint, func(string)) error
}

type conversationResidentLifecycle interface {
	Wake(context.Context, uint) error
	LockRecovery(context.Context, uint) (func(), error)
	AttachResident(context.Context, uint) (*sandbox.Sandbox, error)
}

type conversationResidentHooks interface {
	SetConversationBusyLookup(func(uint) bool)
	SetConversationSandboxDestroyHook(func(uint))
	SetConversationSandboxRecoveredHook(func(uint))
	SetConversationSandboxPausedHook(func(uint))
}

type conversationResidentWorkspace interface {
	WorkspaceCaptureBinder() changes.BindCapture
	GitCredentialResolver() envauth.GitCredentialFunc
	RepositoryCommitLookup() func(id string) (name, email, credentialID string, ok bool)
}

type conversationResidentChat interface {
	MarkModelActivity(uint)
	TakeSandboxAsks(string) ([]models.ReactQuestion, []models.ReactForm)
}

type conversationResidentModel interface {
	ChatModelSettings(context.Context, uint) (sandbox.ChatModelSettings, error)
}
