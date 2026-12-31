package app

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestLateCatalogReadCannotRecreateCheckout(t *testing.T) {
	root := filepath.Join(t.TempDir(), "released", "tree")
	reader := NewAgentService(t.TempDir()).at(root)
	if _, ok, err := reader.Lookup("editor"); err != nil || ok {
		t.Fatalf("late read: %t %v", ok, err)
	}
	if _, err := os.Stat(filepath.Dir(root)); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("late reader recreated checkout")
	}
}
