package api

import (
	"context"
	"errors"
	"io"
)

// ErrSoloSandboxGone identifies a missing workload with no saved file recovery.
var ErrSoloSandboxGone = errors.New("solo sandbox no longer exists")

// ErrArchiveMissing denotes an absent recovery point or archive object.
var ErrArchiveMissing = errors.New("saved workspace recovery point is missing")

// ErrArchiveChecksum identifies a completed read of a corrupt recovery point.
var ErrArchiveChecksum = errors.New("stored workspace archive failed checksum verification")

// ErrRestoreClaimLost prevents a stale worker from settling another attempt.
var ErrRestoreClaimLost = errors.New("sandbox restore ownership lost")

// ResumePoint represents the verified backup source for a workspace.
type ResumePoint struct {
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
	Name, Password  string
	RecordedRunning bool
	InterruptedSave bool
	SavedFiles      bool
	SavedSnapshot   bool
	DetectRecovery  bool
	Solo            bool
	ClaimRestore    func(context.Context) (context.Context, func(), error)
	RecoverOriginal func() error
	Touch           func()
	NotifyPaused    func()
	LatestPoint     func() (ResumePoint, bool)
	Reserve         func() (release func(keep bool), err error)
	Teardown        func()
	RecordFailure   func(error, bool)
	RecordRunning   func(ResidentEndpoint) error
}
