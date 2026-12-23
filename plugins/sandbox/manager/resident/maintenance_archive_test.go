package resident

import (
	"context"
	"errors"
	"io"
	"testing"
	"time"

	"github.com/cocofhu/grasp/plugins/storage/objectstore"
)

type pausedBackup struct {
	objectstore.Store
	start, release chan struct{}
	succeed        bool
}

func (s pausedBackup) Put(ctx context.Context, key string, r io.Reader) (objectstore.Object, error) {
	close(s.start)
	select {
	case <-s.release:
		if s.succeed {
			return s.Store.Put(ctx, key, r)
		}
	case <-ctx.Done():
	}
	return objectstore.Object{}, errors.New("regression: failed upload")
}

func TestInFlightArchive(t *testing.T) {
	t.Run("succeeded", func(t *testing.T) { checkInFlightArchive(t, true) })
	t.Run("failed", func(t *testing.T) { checkInFlightArchive(t, false) })
}

func checkInFlightArchive(t *testing.T, success bool) {
	f := newStopFixture(t)
	bucket := pausedBackup{f.store, make(chan struct{}), make(chan struct{}), success}
	f.sbx.SetBackupStore(bucket)
	id := f.row(t).SandboxID
	done := make(chan error, 1)
	go func() { done <- f.sbx.Stop(t.Context(), id) }()
	select {
	case <-bucket.start:
	case err := <-done:
		t.Fatal("early stop", err)
	case <-time.After(5 * time.Second):
		close(bucket.release)
		t.Fatal("upload not reached")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 500*time.Millisecond)
	defer cancel()
	err := f.sbx.PrepareInstallationMaintenance(ctx)
	close(bucket.release)
	stopErr := <-done
	if err == nil {
		t.Fatal("approved maintenance while backup was in flight")
	}
	if (stopErr == nil) != success {
		t.Fatalf("unexpected backup result %v", stopErr)
	}
	if err := f.sbx.CheckInstallationMaintenance(t.Context()); (err == nil) != success {
		t.Fatalf("maintenance after archive, expected safe=%v, got %v", success, err)
	}
}
