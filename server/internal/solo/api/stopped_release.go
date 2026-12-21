package api

import (
	"context"
	"time"
)

// StoppedRelease identifies the saved workspace observed by a delete or
// restart request. Other cancellations do not require a stopped session.
type StoppedRelease struct {
	SessionID, UserID string
	SandboxID         uint
	Restarts          int
	LastActiveAt      *time.Time
}

type stoppedReleaseKey struct{}

func WithStoppedRelease(ctx context.Context, release StoppedRelease) context.Context {
	return context.WithValue(ctx, stoppedReleaseKey{}, release)
}

func StoppedReleaseFromContext(ctx context.Context) (StoppedRelease, bool) {
	release, ok := ctx.Value(stoppedReleaseKey{}).(StoppedRelease)
	return release, ok
}
