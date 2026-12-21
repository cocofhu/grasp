package api

import (
	"context"
	"time"
)

// ReclaimWorkspace is the attached workspace used to prepare a release.
type ReclaimWorkspace struct {
	Activity func(context.Context) (bool, error)
	Save     func(context.Context) error
	Archive  func(context.Context)
	Recheck  func(context.Context, time.Time, bool) error
}

// ReclaimRelease owns the effects tied to an existing release attempt.
type ReclaimRelease struct {
	Name          string
	RecordFailure func(context.Context, error)
	RecordStopped func() error
	Teardown      func()
	Prune         func(context.Context, int) error
}

// ReclaimTarget describes the Sandbox state and workspace admitted for saving.
// The caller holds the per-resident lock for this operation.
type ReclaimTarget struct {
	Release       ReclaimRelease
	IdleSince     time.Time
	OpenWorkspace func(context.Context) (ReclaimWorkspace, error)
	MarkActivity  func()
	HasBackup     func() bool
	BeginSave     func(kind string) (context.Context, error)
	MarkReleasing func() error
	NotifySolo    func(automatic bool)
}
