package api

import (
	"context"
	"errors"
	"io"

	sandbox "github.com/cocofhu/grasp/internal/sandboxgw"
)

// ErrConversationSandboxGone identifies a missing workload with no saved file recovery.
var ErrConversationSandboxGone = errors.New("conversation sandbox no longer exists")

// ResumePoint represents the verified backup source for a workspace.
type ResumePoint struct {
	Key     string
	Verify  func(context.Context) error
	Restore func(context.Context, func(context.Context, io.Reader) error) error
}

// ResidentEndpoint describes the addresses to record after a successful resume.
type ResidentEndpoint struct {
	Host           string
	ACPPort        int
	CodeServerPort int
}

// ResumeTarget uses the original record under the existing per-resident lock.
type ResumeTarget struct {
	Validate        func(context.Context, *sandbox.Sandbox) error
	Name, Password  string
	RecordedRunning bool
	InterruptedSave bool
	SavedFiles      bool
	SavedSnapshot   bool
	DetectRecovery  bool
	RecoverOriginal func() error
	Touch           func()
	NotifyPaused    func()
	LatestPoint     func() (ResumePoint, bool)
	Reserve         func() (release func(keep bool), err error)
	Teardown        func()
	RecordFailure   func(error, bool)
	RecordRunning   func(ResidentEndpoint) error
}
