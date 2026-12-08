package services

import (
	"github.com/cocofhu/grasp/internal/modelconfig/modelconfigtest"
	sandboxapi "github.com/cocofhu/grasp/internal/sandbox/api"
	"github.com/cocofhu/grasp/internal/sandboxgw/sandboxtest"
	"github.com/cocofhu/grasp/internal/sandboxops"
	"github.com/cocofhu/grasp/internal/sandboxops/resident"
	"github.com/cocofhu/grasp/internal/soloflow"
)

type SandboxService = resident.Service
type SandboxOptions = resident.Options
type MemoryTrimPolicy = resident.MemoryTrimPolicy
type SandboxCapacity = sandboxapi.Capacity
type SoloSandboxOpts = soloflow.SoloSandboxOptions
type ChatSwitch = sandboxops.ChatSwitch
type ErrSandboxLimit = sandboxops.ErrSandboxLimit

var (
	NewSandboxService   = resident.New
	NewSandboxGuest     = resident.NewSandboxGuest
	ErrChatModelUnknown = sandboxops.ErrChatModelUnknown
	ErrSoloSandboxGone  = sandboxapi.ErrSoloSandboxGone
)

var (
	fakeACPServer                = sandboxtest.ACPServer
	fakeACPServerWithConnectGate = sandboxtest.ACPServerWithConnectGate
	fakeACPServerFrames          = sandboxtest.ACPServerFrames
	fakeACPServerFramesOnChat    = sandboxtest.ACPServerFramesOnChat
	fakeACPServerStream          = sandboxtest.ACPServerStream
	fakeACPServerGatedStream     = sandboxtest.ACPServerGatedStream
	insertSoloModelConfig        = modelconfigtest.SaveSoloModelConfiguration
	waitFor                      = sandboxtest.WaitFor
	sandboxTestModelBinding      = sandboxtest.FixtureModelBinding
	sandboxTestModelResolver     = sandboxtest.ResolveFixtureModel
	serviceGitValue              = sandboxtest.FixtureRepositoryCredential
)

type restoreChat struct {
	*sandboxtest.RestoreChat
	started chan string
	release chan struct{}
}

func newRestoreChat(blocking bool) *restoreChat {
	fake := sandboxtest.NewRestoreChat(blocking)
	return &restoreChat{RestoreChat: fake, started: fake.Started, release: fake.Release}
}

func (c *restoreChat) seen() []string { return c.Seen() }
