package app

import (
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"testing"

	"github.com/cocofhu/grasp/plugins/agent/catalog/api/clicatalog"
)

func FuzzAgentImportZIP(f *testing.F) {
	const validMetadata = `{"schemaVersion":1,"name":"example","acpBackend":"cursor"}`
	f.Add(uint8(0), []byte(validMetadata), []byte("# Sample rule"))
	f.Add(uint8(1), []byte(validMetadata), []byte{0, 1, 2})
	f.Add(uint8(2), []byte(validMetadata), []byte{})
	f.Add(uint8(0), []byte("invalid JSON"), []byte("nothing to import"))
	f.Fuzz(func(t *testing.T, shape uint8, metadata, body []byte) {
		if len(metadata) > 4096 || len(body) > 4096 {
			t.Skip()
		}

		// Use only bounded ZIPs with fixed, normal file names and synthetic
		// contents. Cover create, overwrite and incomplete archive handling.
		raw := buildTestZip(t, metadata, map[string][]byte{"rules/example.md": body})
		root := t.TempDir()
		agents := filepath.Join(root, "agents")
		sibling := filepath.Join(agents, "other-agent")
		if err := os.MkdirAll(sibling, 0o700); err != nil {
			t.Fatal(err)
		}
		marker := filepath.Join(sibling, "keep.txt")
		const sentinel = "sibling stays intact"
		if err := os.WriteFile(marker, []byte(sentinel), 0o600); err != nil {
			t.Fatal(err)
		}

		service := NewAgentService(agents)
		const target = "example-agent"
		mode := ImportZIPCreate
		switch shape % 3 {
		case 1:
			if err := service.Save(Agent{Name: target, AcpBackend: clicatalog.BackendCursor}); err != nil {
				t.Fatal(err)
			}
			mode = ImportZIPOverwrite
		case 2:
			raw = raw[:len(raw)/2]
		}
		// Rejection is valid for malformed metadata or an incomplete ZIP.
		_, _ = service.ImportZIP(raw, target, mode)

		targetDir := filepath.Join(agents, target)
		err := filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			switch {
			case path == targetDir && entry.IsDir():
				return filepath.SkipDir
			case (path == root || path == agents || path == sibling) && entry.IsDir():
				return nil
			case path == filepath.Join(agents, ".catalog.lock") && entry.Type().IsRegular():
				return checkCatalogLock(entry)
			case path == marker && entry.Type().IsRegular():
				return nil
			default:
				return fmt.Errorf("unexpected entry outside the target agent directory: %s", filepath.Base(path))
			}
		})
		if err != nil {
			t.Fatal(err)
		}
		if contents, err := os.ReadFile(marker); err != nil || string(contents) != sentinel {
			t.Fatal("import changed a file outside the target agent directory")
		}
	})
}

func checkCatalogLock(entry fs.DirEntry) error {
	info, err := entry.Info()
	if err != nil || info.Size() != 0 {
		return fmt.Errorf("import changed catalog lock")
	}
	return nil
}
