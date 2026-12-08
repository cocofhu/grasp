package services

import (
	"context"

	agentapi "github.com/cocofhu/grasp/internal/agentcatalog/api"
	"github.com/cocofhu/grasp/internal/envauth"
	"github.com/cocofhu/grasp/internal/models"
	sandboxapi "github.com/cocofhu/grasp/internal/sandbox/api"
	sandbox "github.com/cocofhu/grasp/internal/sandboxgw"
	"github.com/cocofhu/grasp/internal/sandboxops"
	"github.com/cocofhu/grasp/internal/solobackup"
	"github.com/cocofhu/grasp/internal/workspacechanges"
)

// SoloResidents are the shared Sandbox operations used by a Solo session.
type SoloResidents interface {
	soloChatter
	soloModelAligner
	Get(uint) (*sandboxapi.Resident, error)
	GetView(context.Context, uint) (*sandboxops.SandboxView, error)
	EffectiveAgent(agentapi.Agent) agentapi.Agent
	LockRecovery(context.Context, uint) (func(), error)
	AttachResident(context.Context, uint) (*sandbox.Sandbox, error)
	RestartSoloAgent(context.Context, uint) error
	CachedRecoveryKind(*sandboxapi.Resident) (models.SandboxRecoveryKind, bool)
	KnownIdleReclaimExempt(*sandboxapi.Resident) bool
	WorkspaceCaptureBinder() workspacechanges.BindCapture
	GitCredentialResolver() envauth.GitCredentialFunc
	ProjectCommitLookup() func(id string) (name, email, credentialID string, ok bool)
	SoloAskNamespace(uint) string
	TakeSandboxAsks(string) ([]models.ReactQuestion, []models.ReactForm)
	SetSoloBusyLookup(func(uint) bool)
	SetSoloSandboxDestroyHook(func(uint))
	SetSoloSandboxRecoveredHook(func(uint))
	SetSoloSandboxPausedHook(func(uint))
	OpenSoloSandbox(context.Context, sandboxapi.SoloSandboxOptions) (*sandboxapi.Resident, error)
	EnsureSoloRunning(context.Context, uint) error
	ResumeSolo(context.Context, uint) (bool, error)
	Reclaim(context.Context, uint) error
	CancelSandbox(context.Context, uint) error
	SupportsSteer(uint) bool
	WaitReady(context.Context, uint, func(string)) error
	ExternalSessions(uint) int
	MarkModelActivity(uint)
	SetBackupStore(solobackup.Store)
	LiveConfigRoot(uint) string
	PreparedExecution(uint, string) (sandboxops.PreparedExecution, bool)
	ChatModelSettings(context.Context, uint, ...string) (sandbox.ChatModelSettings, error)
	AlignSoloModelRoute(context.Context, uint, agentapi.Agent) (bool, error)
	AlignSoloModelSelection(context.Context, uint, agentapi.Agent, sandboxapi.RouteSelection) (bool, error)
}
