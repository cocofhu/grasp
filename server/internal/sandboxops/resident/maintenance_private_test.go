package resident

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestMaintenanceArchiveIsPrivateAndRejectsSymlinks(t *testing.T) {
	src, dst := t.TempDir(), filepath.Join(t.TempDir(), "archive")
	if err := os.WriteFile(filepath.Join(src, "auth.json"), []byte("private"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := copyPrivateTree(src, dst); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(filepath.Join(dst, "auth.json"))
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0600 {
		t.Fatal("archive exposed private files")
	}
	if err = os.Symlink(filepath.Join(src, "auth.json"), filepath.Join(src, "link")); err != nil {
		t.Fatal(err)
	}
	if err = copyPrivateTree(src, dst); err == nil || !strings.Contains(err.Error(), "symlink") {
		t.Fatal("unsafe archive accepted symlink")
	}
}
