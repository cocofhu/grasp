package gateway

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/cocofhu/grasp/internal/databasetest/objecttest"
)

func TestReadOnlySSHKey(t *testing.T) {
	path := objecttest.SSHKey(t)
	first, err := LoadDataPlaneKey(path)
	if err != nil || first.authorized == "" {
		t.Fatal(err)
	}
	second, err := LoadDataPlaneKey(path)
	if err != nil || second.authorized != first.authorized {
		t.Fatalf("different public keys: %v", err)
	}
	missing := filepath.Join(t.TempDir(), "missing")
	for _, bad := range []string{"", missing} {
		if _, err := LoadDataPlaneKey(bad); err == nil {
			t.Fatal("accepted missing key")
		}
	}
	if _, err := os.Stat(missing); !os.IsNotExist(err) {
		t.Fatal("created a replacement key")
	}
	if err := os.WriteFile(path, []byte("invalid"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadDataPlaneKey(path); err == nil {
		t.Fatal("accepted damaged key")
	}
	if got, _ := os.ReadFile(path); string(got) != "invalid" {
		t.Fatal("overwrote damaged key")
	}
}
