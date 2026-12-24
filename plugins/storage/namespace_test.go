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
	if err := bindDirectories([]string{dir}, "installed", true); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("joined a missing volume: %v", err)
	}
	var workers sync.WaitGroup
	for range 8 {
		workers.Go(func() {
			if err := bindDirectories([]string{dir}, "installed", false); err != nil {
				t.Error(err)
			}
		})
	}
	workers.Wait()
	if err := bindDirectories([]string{dir}, "installed", true); err != nil {
		t.Fatal(err)
	}
	for _, join := range []bool{false, true} {
		if err := bindDirectories([]string{dir}, "foreign", join); !errors.Is(err, tenant.ErrMismatch) {
			t.Fatalf("volume reused: %v", err)
		}
	}
	if entries, err := os.ReadDir(dir); err != nil || len(entries) != 1 {
		t.Fatalf("leaked partial markers: %d %v", len(entries), err)
	}
}

func TestBindingFailurePreservesExistingMarker(t *testing.T) {
	first, second := t.TempDir(), t.TempDir()
	if err := bindDirectories([]string{first}, "installed", false); err != nil {
		t.Fatal(err)
	}
	if err := bindDirectories([]string{second}, "foreign", false); err != nil {
		t.Fatal(err)
	}
	if err := bindDirectories([]string{first, second}, "installed", false); !errors.Is(err, tenant.ErrMismatch) {
		t.Fatal(err)
	}
	for dir, id := range map[string]string{first: "installed", second: "foreign"} {
		if err := bindDirectories([]string{dir}, id, true); err != nil {
			t.Fatal(err)
		}
	}
}
