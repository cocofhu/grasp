package session

import (
	"context"

	changes "github.com/cocofhu/grasp/internal/workspacechanges/api/capture"

	agentapi "github.com/cocofhu/grasp/internal/agentcatalog/api"
	"github.com/cocofhu/grasp/internal/envauth"
	"github.com/cocofhu/grasp/internal/models"

	sandboxrecord "github.com/cocofhu/grasp/internal/sandbox/api/record"

	sandbox "github.com/cocofhu/grasp/internal/sandboxgw"
	"github.com/cocofhu/grasp/internal/sandboxops"
	"github.com/cocofhu/grasp/internal/solobackup"
)

// SoloResidents are the shared Sandbox operations used by a Solo session.
type SoloResidents interface {
	soloResidentLookup
	soloResidentLifecycle
	soloResidentHooks
	soloResidentWorkspace
	soloResidentChat
	soloResidentModel
}

type soloResidentLookup interface {
	WorkspaceDir() string
	Get(uint) (*sandboxrecord.Resident, error)
	GetView(context.Context, uint) (*sandboxops.SandboxView, error)
	EffectiveAgent(agentapi.Agent) agentapi.Agent
	RecoveryKindForView(*sandboxrecord.Resident) models.SandboxRecoveryKind
	ExternalSessions(uint) int
	WaitReady(context.Context, uint, func(string)) error
}

type soloResidentLifecycle interface {
	EnsureSoloRunning(context.Context, uint) error
	LockRecovery(context.Context, uint) (func(), error)
	AttachResident(context.Context, uint) (*sandbox.Sandbox, error)
	SetBackupStore(solobackup.Store)
}

type soloResidentHooks interface {
	SetSoloBusyLookup(func(uint) bool)
	SetSoloSandboxDestroyHook(func(uint))
	SetSoloSandboxRecoveredHook(func(uint))
	SetSoloSandboxPausedHook(func(uint))
}

type soloResidentWorkspace interface {
	WorkspaceCaptureBinder() changes.BindCapture
	GitCredentialResolver() envauth.GitCredentialFunc
	RepositoryCommitLookup() func(id string) (name, email, credentialID string, ok bool)
}

type soloResidentChat interface {
	MarkModelActivity(uint)
	TakeSandboxAsks(string) ([]models.ReactQuestion, []models.ReactForm)
}

type soloResidentModel interface {
	ChatModelSettings(context.Context, uint) (sandbox.ChatModelSettings, error)
}
