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
	if err := bindDirectory(dir, "installed", true); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("joined a missing volume: %v", err)
	}
	var workers sync.WaitGroup
	for range 8 {
		workers.Go(func() {
			if err := bindDirectory(dir, "installed", false); err != nil {
				t.Error(err)
			}
		})
	}
	workers.Wait()
	if err := bindDirectory(dir, "installed", true); err != nil {
		t.Fatal(err)
	}
	for _, join := range []bool{false, true} {
		if err := bindDirectory(dir, "foreign", join); !errors.Is(err, tenant.ErrMismatch) {
			t.Fatalf("volume reused: %v", err)
		}
	}
	if entries, err := os.ReadDir(dir); err != nil || len(entries) != 1 {
		t.Fatalf("leaked partial markers: %d %v", len(entries), err)
	}
}
