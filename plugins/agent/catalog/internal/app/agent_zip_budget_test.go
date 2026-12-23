package app

import (
	"archive/zip"
	"bytes"
	"errors"
	"strings"
	"testing"

	"github.com/cocofhu/grasp/plugins/agent/catalog/api/clicatalog"
	"github.com/cocofhu/grasp/plugins/agent/catalog/api/profile"
)

func TestImportZIPReaderRejectsBudgetBeforeChangingWorkspace(t *testing.T) {
	s := NewAgentService(t.TempDir())
	if err := s.Save(Agent{
		Name: "existing", AcpBackend: clicatalog.BackendClaudeCode,
		Files: []AgentFile{{Path: "README.md", Content: "keep this"}},
	}); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name string
		mode ImportZIPMode
	}{
		{name: "new-agent", mode: ImportZIPCreate},
		{name: "existing", mode: ImportZIPOverwrite},
	} {
		_, err := s.ImportZIPReader(bytes.NewReader(nil), maxAgentZippedBytes+1, tc.name, tc.mode)
		if !errors.Is(err, profile.ErrAgentZIPBudget) {
			t.Fatalf("oversize import for %q: %v", tc.name, err)
		}
	}
	if s.Exists("new-agent") {
		t.Fatal("rejected import created an agent")
	}
	agent, ok := s.Get("existing")
	if !ok || len(agent.Files) != 1 || agent.Files[0].Content != "keep this" {
		t.Fatal("rejected overwrite changed the workspace")
	}
}

func TestParseAgentZIPBudgets(t *testing.T) {
	contents := []AgentFile{
		{Path: "agent.json", Content: `{"name":"check","schemaVersion":1,"acpBackend":"cursor"}`},
		{Path: "README.md", Content: "hello"},
		{Path: "notes.md", Content: "more"},
	}
	var archive bytes.Buffer
	zipWriter := zip.NewWriter(&archive)
	var expanded int64
	for _, file := range contents {
		entry, err := zipWriter.Create(file.Path)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := entry.Write([]byte(file.Content)); err != nil {
			t.Fatal(err)
		}
		expanded += int64(len(file.Content))
	}
	if err := zipWriter.Close(); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name    string
		budget  agentZIPBudget
		wantErr error
	}{
		{name: "exact total and count", budget: agentZIPBudget{maxEntries: 3, remaining: expanded}},
		{name: "expanded bytes", budget: agentZIPBudget{maxEntries: 3, remaining: expanded - 1}, wantErr: profile.ErrAgentZIPBudget},
		{name: "entry count", budget: agentZIPBudget{maxEntries: 2, remaining: expanded}, wantErr: profile.ErrAgentZIPBudget},
	} {
		t.Run(tc.name, func(t *testing.T) {
			before := tc.budget.remaining
			_, files, err := parseZipAgent(bytes.NewReader(archive.Bytes()), int64(archive.Len()), "", 0, &tc.budget)
			if !errors.Is(err, tc.wantErr) {
				t.Fatalf("parse error = %v, want %v", err, tc.wantErr)
			}
			if tc.wantErr != nil && tc.budget.remaining != before {
				t.Fatalf("over-budget ZIP consumed %d bytes before rejection", before-tc.budget.remaining)
			}
			if tc.wantErr == nil && (tc.budget.remaining != 0 || len(files) != 2) {
				t.Fatalf("remaining budget = %d, files = %d", tc.budget.remaining, len(files))
			}
		})
	}
}

func TestAgentZIPDirectoryChecksOnlySelectedContent(t *testing.T) {
	budget := agentZIPBudget{maxEntries: 3, remaining: maxAgentExpandedBytes}
	meta := &zip.File{FileHeader: zip.FileHeader{Name: "./agent.json", UncompressedSize64: maxAgentZIPMetadataBytes}}
	entries := []*zip.File{
		{FileHeader: zip.FileHeader{Name: "./agents/other/file", UncompressedSize64: maxAgentExpandedBytes}},
		{FileHeader: zip.FileHeader{Name: "notes.md", UncompressedSize64: 1}},
		meta,
	}
	if err := budget.checkDirectory(entries, ""); err != nil {
		t.Fatalf("skipped bundle content consumed the single-agent budget: %v", err)
	}
	meta.UncompressedSize64++
	if err := budget.checkDirectory(entries, ""); !errors.Is(err, profile.ErrAgentZIPBudget) {
		t.Fatalf("oversized trailing metadata: %v", err)
	}
}

func TestImportZIPReaderAcceptsLargeValidWorkspace(t *testing.T) {
	s := NewAgentService(t.TempDir())
	content := strings.Repeat("Release notes and implementation details.\n", 8192)
	files := map[string][]byte{
		"docs/requirements.md": []byte(content),
		"docs/design.md":       []byte(content),
		"docs/verification.md": []byte(content),
	}
	source := NewAgentService(t.TempDir())
	original := Agent{Name: "notes", AcpBackend: clicatalog.BackendClaudeCode, MCP: presetServersForTest()}
	for path, data := range files {
		original.Files = append(original.Files, AgentFile{Path: path, Content: string(data)})
	}
	if err := source.Save(original); err != nil {
		t.Fatal(err)
	}
	raw, err := source.ExportZIP(original.Name)
	if err != nil {
		t.Fatal(err)
	}
	agent, err := s.ImportZIPReader(bytes.NewReader(raw), int64(len(raw)), "imported", ImportZIPCreate)
	if err != nil {
		t.Fatal(err)
	}
	if len(agent.Files) != len(files) {
		t.Fatalf("imported %d files, want %d", len(agent.Files), len(files))
	}
	for _, file := range agent.Files {
		if file.Content != string(files[file.Path]) {
			t.Fatalf("changed file %q", file.Path)
		}
	}
}
