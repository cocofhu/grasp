package services

import (
	"context"

	agentapi "github.com/cocofhu/grasp/internal/agentcatalog/api"
	"github.com/cocofhu/grasp/internal/envauth"
	"github.com/cocofhu/grasp/internal/models"
	sandboxapi "github.com/cocofhu/grasp/internal/sandbox/api"
	sandboxrecord "github.com/cocofhu/grasp/internal/sandbox/record"
	sandbox "github.com/cocofhu/grasp/internal/sandboxgw"
	"github.com/cocofhu/grasp/internal/sandboxops"
	"github.com/cocofhu/grasp/internal/solobackup"
	"github.com/cocofhu/grasp/internal/soloflow"
	"github.com/cocofhu/grasp/internal/workspacechanges"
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
	Get(uint) (*sandboxrecord.Resident, error)
	GetView(context.Context, uint) (*sandboxops.SandboxView, error)
	EffectiveAgent(agentapi.Agent) agentapi.Agent
	CachedRecoveryKind(*sandboxrecord.Resident) (models.SandboxRecoveryKind, bool)
	KnownIdleReclaimExempt(*sandboxrecord.Resident) bool
	ExternalSessions(uint) int
	WaitReady(context.Context, uint, func(string)) error
}

type soloResidentLifecycle interface {
	OpenSoloSandbox(context.Context, soloflow.SoloSandboxOptions) (*sandboxrecord.Resident, error)
	EnsureSoloRunning(context.Context, uint) error
	ResumeSolo(context.Context, uint) (bool, error)
	Reclaim(context.Context, uint) error
	CancelSandbox(context.Context, uint) error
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
	WorkspaceCaptureBinder() workspacechanges.BindCapture
	GitCredentialResolver() envauth.GitCredentialFunc
	ProjectCommitLookup() func(id string) (name, email, credentialID string, ok bool)
}

type soloResidentChat interface {
	soloChatter
	SupportsSteer(uint) bool
	MarkModelActivity(uint)
	SoloAskNamespace(uint) string
	TakeSandboxAsks(string) ([]models.ReactQuestion, []models.ReactForm)
}

type soloResidentModel interface {
	soloModelAligner
	RestartSoloAgent(context.Context, uint) error
	LiveConfigRoot(uint) string
	PreparedExecution(uint, string) (sandboxops.PreparedExecution, bool)
	ChatModelSettings(context.Context, uint, ...string) (sandbox.ChatModelSettings, error)
	AlignSoloModelRoute(context.Context, uint, agentapi.Agent) (bool, error)
	AlignSoloModelSelection(context.Context, uint, agentapi.Agent, sandboxapi.RouteSelection) (bool, error)
}
