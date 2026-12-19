package app

import (
	"archive/zip"
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/cocofhu/grasp/internal/agentcatalog/api/profile"
	"github.com/cocofhu/grasp/internal/clicatalog"
)

func TestExportImportZIPRoundTrip(t *testing.T) {
	root := t.TempDir()
	s := NewAgentService(root)

	binary := []byte{0x00, 0x01, 0xFF, 0xFE, 0x89, 0x50, 0x4E, 0x47}
	err := s.Save(Agent{
		Name:       "trip",
		AcpBackend: clicatalog.BackendClaudeCode,
		Language:   "en",
		Env:        map[string]string{"APP_URL": "https://gl.example"},
		MCP:        presetServersForTest(),
		Files: []AgentFile{
			{Path: "rules/trip.md", Content: "# trip"},
			{Path: "assets/logo.bin", Content: string(binary)},
		},
	})
	if err != nil {
		t.Fatal(err)
	}

	raw, err := s.ExportZIP("trip")
	if err != nil {
		t.Fatalf("ExportZIP: %v", err)
	}

	s2 := NewAgentService(t.TempDir())
	imported, err := s2.ImportZIP(raw, "trip-copy", ImportZIPCreate)
	if err != nil {
		t.Fatalf("ImportZIP: %v", err)
	}
	if imported.Name != "trip-copy" {
		t.Fatalf("name = %q", imported.Name)
	}
	if imported.Env["APP_URL"] != "https://gl.example" {
		t.Fatalf("env not preserved: %+v", imported.Env)
	}
	if imported.AcpBackend != clicatalog.BackendClaudeCode {
		t.Fatalf("acpBackend = %q, want %s", imported.AcpBackend, clicatalog.BackendClaudeCode)
	}
	if imported.Language != "en" {
		t.Fatalf("language = %q, want en", imported.Language)
	}
	if len(imported.Files) != 2 {
		t.Fatalf("files = %d", len(imported.Files))
	}
	var gotBin string
	for _, f := range imported.Files {
		if f.Path == "assets/logo.bin" {
			gotBin = f.Content
		}
	}
	if gotBin != string(binary) {
		t.Fatalf("binary round-trip failed")
	}
}

func TestImportZIPRejectsInvalidLanguage(t *testing.T) {
	s := NewAgentService(t.TempDir())
	raw := buildTestZip(t, []byte(`{"name":"x","schemaVersion":1,"acpBackend":"cursor","language":"en-US"}`), nil)
	if _, err := s.ImportZIP(raw, "x", ImportZIPCreate); !errors.Is(err, ErrInvalidAgentLanguage) {
		t.Fatalf("invalid import language: %v", err)
	}
	if s.Exists("x") {
		t.Fatal("rejected ZIP left an Agent behind")
	}
}

func TestImportZIPRejectsBadSchema(t *testing.T) {
	s := NewAgentService(t.TempDir())
	meta := []byte(`{"name":"x","schemaVersion":99,"exportedAt":"2026-01-01T00:00:00Z"}`)
	raw := buildTestZip(t, meta, nil)
	if _, err := s.ImportZIP(raw, "x", ImportZIPCreate); err == nil {
		t.Fatal("expected schema error")
	}
}

func TestImportZIPRejectsPathTraversal(t *testing.T) {
	s := NewAgentService(t.TempDir())
	meta := []byte(`{"name":"x","schemaVersion":1,"exportedAt":"2026-01-01T00:00:00Z"}`)
	raw := buildTestZip(t, meta, map[string][]byte{"../evil.txt": []byte("bad")})
	if _, err := s.ImportZIP(raw, "x", ImportZIPCreate); err == nil {
		t.Fatal("expected path traversal error")
	}
}

func TestImportZIPOverwriteClearsOldFiles(t *testing.T) {
	root := t.TempDir()
	s := NewAgentService(root)

	if err := s.Save(Agent{
		AcpBackend: clicatalog.BackendCursor,
		Name:       "target",
		Files: []AgentFile{
			{Path: "rules/old.md", Content: "old"},
			{Path: "skills/keep/SKILL.md", Content: "keep"},
		},
	}); err != nil {
		t.Fatal(err)
	}

	meta := []byte(`{"name":"target","inheritModel":false,"acpBackend":"cursor","schemaVersion":1,"exportedAt":"2026-01-01T00:00:00Z","mcp":[]}`)
	raw := buildTestZip(t, meta, map[string][]byte{"rules/new.md": []byte("new")})

	if _, err := s.ImportZIP(raw, "target", ImportZIPOverwrite); err != nil {
		t.Fatalf("ImportZIP overwrite: %v", err)
	}

	got, ok := s.Get("target")
	if !ok {
		t.Fatal("agent missing")
	}
	if len(got.Files) != 1 || got.Files[0].Path != "rules/new.md" {
		t.Fatalf("unexpected files after overwrite: %+v", got.Files)
	}
	if _, err := os.Stat(filepath.Join(root, "target", profile.WorkDirName, "skills", "keep", "SKILL.md")); !os.IsNotExist(err) {
		t.Fatal("old cursor file should be removed on overwrite")
	}
}

func TestImportZIPAcpBackendCreateAndOverwrite(t *testing.T) {
	s := NewAgentService(t.TempDir())
	if err := s.Save(Agent{Name: "src", AcpBackend: clicatalog.BackendTrae}); err != nil {
		t.Fatal(err)
	}
	raw, err := s.ExportZIP("src")
	if err != nil {
		t.Fatal(err)
	}
	dst := NewAgentService(t.TempDir())
	created, err := dst.ImportZIP(raw, "src-copy", ImportZIPCreate)
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	if created.AcpBackend != clicatalog.BackendTrae {
		t.Fatalf("create acpBackend=%q", created.AcpBackend)
	}
	if err := dst.Save(Agent{Name: "src-copy", AcpBackend: clicatalog.BackendCursor}); err != nil {
		t.Fatal(err)
	}
	over, err := dst.ImportZIP(raw, "src-copy", ImportZIPOverwrite)
	if err != nil {
		t.Fatalf("overwrite: %v", err)
	}
	if over.AcpBackend != clicatalog.BackendTrae {
		t.Fatalf("overwrite acpBackend=%q", over.AcpBackend)
	}
}

func TestImportZIPMissingAcpBackendRejected(t *testing.T) {
	s := NewAgentService(t.TempDir())
	meta := []byte(`{"name":"nobackend","inheritModel":false,"schemaVersion":1,"exportedAt":"2026-01-01T00:00:00Z"}`)
	raw := buildTestZip(t, meta, map[string][]byte{"rules/a.md": []byte("a")})
	if _, err := s.ImportZIP(raw, "nobackend", ImportZIPCreate); !errors.Is(err, profile.ErrInvalidAcpBackend) {
		t.Fatalf("err=%v want profile.ErrInvalidAcpBackend", err)
	}
}

func TestImportZIPMissingAgentJSON(t *testing.T) {
	s := NewAgentService(t.TempDir())
	buf := &bytes.Buffer{}
	zw := zip.NewWriter(buf)
	w, _ := zw.Create("rules/x.md")
	_, _ = w.Write([]byte("x"))
	_ = zw.Close()
	if _, err := s.ImportZIP(buf.Bytes(), "x", ImportZIPCreate); err == nil {
		t.Fatal("expected missing agent.json error")
	}
}

func TestImportedAgentKeepsEmptyToolsAndMCP(t *testing.T) {
	src := NewAgentService(t.TempDir())
	if err := src.Save(Agent{Name: "empty", AcpBackend: clicatalog.BackendCursor}); err != nil {
		t.Fatal(err)
	}
	data, err := src.ExportZIP("empty")
	if err != nil {
		t.Fatal(err)
	}
	dst := NewAgentService(t.TempDir())
	imported, err := dst.ImportZIP(data, "empty", ImportZIPCreate)
	if err != nil {
		t.Fatal(err)
	}
	if len(imported.MCP) != 0 || imported.Capabilities != nil {
		t.Fatalf("unexpected grants after import: %+v", imported)
	}
}
