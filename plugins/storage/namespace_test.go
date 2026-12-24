package storage

import (
	"errors"
	"os"
	"path/filepath"
	"sync"
	"testing"

	"github.com/cocofhu/grasp/plugins/storage/tenant"
)

func TestVolumeOwnership(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "files")
	if _, err := (volumeSet{dir}).Bind("installed", true); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("joined a missing volume: %v", err)
	}
	var workers sync.WaitGroup
	for range 8 {
		workers.Go(func() {
			if _, err := (volumeSet{dir}).Bind("installed", false); err != nil {
				t.Error(err)
			}
		})
	}
	workers.Wait()
	if _, err := (volumeSet{dir}).Bind("installed", true); err != nil {
		t.Fatal(err)
	}
	for _, join := range []bool{false, true} {
		if _, err := (volumeSet{dir}).Bind("foreign", join); !errors.Is(err, tenant.ErrMismatch) {
			t.Fatalf("volume reused: %v", err)
		}
	}
	if entries, err := os.ReadDir(dir); err != nil || len(entries) != 1 {
		t.Fatalf("leaked partial markers: %d %v", len(entries), err)
	}
}

func TestBindingFailurePreservesExistingMarker(t *testing.T) {
	first, second := t.TempDir(), t.TempDir()
	if _, err := (volumeSet{first}).Bind("installed", false); err != nil {
		t.Fatal(err)
	}
	if _, err := (volumeSet{second}).Bind("foreign", false); err != nil {
		t.Fatal(err)
	}
	if _, err := (volumeSet{first, second}).Bind("installed", false); !errors.Is(err, tenant.ErrMismatch) {
		t.Fatal(err)
	}
	for dir, id := range map[string]string{first: "installed", second: "foreign"} {
		if _, err := (volumeSet{dir}).Bind(id, true); err != nil {
			t.Fatal(err)
		}
	}
}

func TestMarkerRollbackPreservesReplacements(t *testing.T) {
	dir := t.TempDir()
	rollback, err := (volumeSet{dir}).Bind("installed", false)
	if err != nil {
		t.Fatal(err)
	}
	replacement := filepath.Join(dir, "replacement")
	if err := os.WriteFile(replacement, []byte("installed"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(replacement, filepath.Join(dir, markerName)); err != nil {
		t.Fatal(err)
	}
	if err := rollback(); !errors.Is(err, tenant.ErrMismatch) {
		t.Fatalf("rollback accepted a different file: %v", err)
	}
	if _, err := (volumeSet{dir}).Bind("installed", true); err != nil {
		t.Fatalf("replacement lost: %v", err)
	}
}

func TestPartialBindingDefersCompensation(t *testing.T) {
	first, second := t.TempDir(), t.TempDir()
	if _, err := (volumeSet{second}).Bind("foreign", false); err != nil {
		t.Fatal(err)
	}
	undo, err := (volumeSet{first, second}).Bind("installed", false)
	if !errors.Is(err, tenant.ErrMismatch) || undo == nil {
		t.Fatalf("missing compensation for partial binding: %v", err)
	}
	if _, err := (volumeSet{first}).Bind("installed", true); err != nil {
		t.Fatalf("removed link without rechecking the installation: %v", err)
	}
	if err := undo(); err != nil {
		t.Fatal(err)
	}
	if _, err := (volumeSet{first}).Bind("installed", true); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("link not compensated: %v", err)
	}
	if _, err := (volumeSet{second}).Bind("foreign", true); err != nil {
		t.Fatal(err)
	}
}
