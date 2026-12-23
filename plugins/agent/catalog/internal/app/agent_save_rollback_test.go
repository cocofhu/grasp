package app

import (
	"errors"
	"testing"
	"time"

	"github.com/cocofhu/grasp/plugins/agent/api/grants"
	"github.com/cocofhu/grasp/plugins/agent/catalog/api/clicatalog"
	"github.com/cocofhu/grasp/plugins/agent/catalog/api/profile"
)

// conflictingFiles passes validation but fails on write: "a" is written as a
// file, then "a/b" needs "a" to be a directory.
var conflictingFiles = []AgentFile{{Path: "a", Content: "x"}, {Path: "a/b", Content: "y"}}

func TestSave_validationFailureTouchesNoDisk(t *testing.T) {
	s := NewAgentService(t.TempDir())
	err := s.Save(Agent{Name: "probe", Files: []AgentFile{}})
	if !errors.Is(err, profile.ErrInvalidAcpBackend) {
		t.Fatalf("want profile.ErrInvalidAcpBackend, got %v", err)
	}
	if s.Exists("probe") {
		t.Fatal("agent dir created before acpBackend validation")
	}
}

func TestSave_writeFailureRollsBackNewAgent(t *testing.T) {
	s := NewAgentService(t.TempDir())
	if err := s.Save(Agent{Name: "probe", AcpBackend: clicatalog.BackendCursor, Files: conflictingFiles}); err == nil {
		t.Fatal("want a write error")
	}
	if s.Exists("probe") {
		t.Fatal("half-written new agent left on disk")
	}
	if got := s.List(); len(got) != 0 {
		t.Fatalf("List() = %v, want empty", got)
	}
}

func TestSave_writeFailureKeepsExistingAgent(t *testing.T) {
	s := NewAgentService(t.TempDir())
	if err := s.Save(Agent{Name: "keep", AcpBackend: clicatalog.BackendCursor}); err != nil {
		t.Fatal(err)
	}
	if err := s.Save(Agent{Name: "keep", AcpBackend: clicatalog.BackendCursor, Files: conflictingFiles}); err == nil {
		t.Fatal("want a write error")
	}
	if !s.Exists("keep") {
		t.Fatal("failed update deleted an existing agent")
	}
}

// SaveAgentWithVcs must validate before EnsureBaseline, which would otherwise
// commit a baseline revision for a save that is then rejected.
func TestSaveAgentWithVcs_validationFailureRecordsNothing(t *testing.T) {
	s := NewAgentService(t.TempDir())
	if err := s.Save(Agent{Name: "v1", AcpBackend: clicatalog.BackendCursor}); err != nil {
		t.Fatal(err)
	}
	_, err := s.SaveAgentWithVcs(Agent{Name: "v1", AcpBackend: clicatalog.BackendCursor,
		CredentialBindings: map[string]*string{" padded": nil}}, "u", "r", true)
	revs, listErr := s.vcs.ListRevisions("v1", 10)
	if listErr != nil {
		t.Fatal(listErr)
	}
	if len(revs) != 0 {
		t.Fatalf("rejected save recorded %d revisions", len(revs))
	}
	if !errors.Is(err, profile.ErrInvalidAgent) {
		t.Fatalf("want profile.ErrInvalidAgent, got %v", err)
	}
}

func TestConcurrentCatalogSaveAndRename(t *testing.T) {
	root := t.TempDir()
	a, b := NewAgentService(root), NewAgentService(root)
	agent := Agent{Name: "writer", AcpBackend: clicatalog.BackendCursor}
	if err := a.Save(agent); err != nil {
		t.Fatal(err)
	}
	entered, release := make(chan struct{}), make(chan struct{})
	a.validateCapabilities = func(string, *grants.AgentCapabilities) error {
		select {
		case <-entered:
		default:
			close(entered)
		}
		<-release
		return nil
	}
	agent.Capabilities = &grants.AgentCapabilities{}
	agent.Files = []AgentFile{{Path: "part1.txt", Content: "one"}, {Path: "rules/last.md", Content: "two"}}
	saved, renamed := make(chan error, 1), make(chan error, 1)
	go func() { _, err := a.SaveAgentWithVcs(agent, "test", "edit", true); saved <- err }()
	select {
	case <-entered:
	case <-time.After(2 * time.Second):
		close(release)
		t.Fatal("save did not enter validation")
	}
	go func() { renamed <- b.Rename("writer", "edited") }()
	select {
	case err := <-renamed:
		close(release)
		t.Fatalf("rename passed a save in progress: %v", err)
	case <-time.After(100 * time.Millisecond):
	}
	close(release)
	if err := <-saved; err != nil {
		t.Fatal(err)
	}
	if err := <-renamed; err != nil {
		t.Fatal(err)
	}
	got, ok := b.Get("edited")
	if !ok || a.Exists("writer") || !agentHasFilePath(got, "rules/last.md") || !agentHasFilePath(got, "part1.txt") {
		t.Fatalf("split files: %+v", got.Files)
	}
	if revs, err := a.ListRevisions("edited", 10); err != nil || len(revs) == 0 {
		t.Fatalf("lost history: %v %v", revs, err)
	}
}

func TestSharedCatalogReadWaitsForCompleteProfile(t *testing.T) {
	root := t.TempDir()
	writer, reader := NewAgentService(root), NewAgentService(root)
	agent := Agent{Name: "review", AcpBackend: clicatalog.BackendCursor}
	if err := writer.Save(agent); err != nil {
		t.Fatal(err)
	}
	entered, release := make(chan struct{}), make(chan struct{})
	writer.validateCapabilities = func(string, *grants.AgentCapabilities) error {
		close(entered)
		<-release
		return nil
	}
	agent.Capabilities = &grants.AgentCapabilities{}
	agent.Files = []AgentFile{{Path: "first.md", Content: "a"}, {Path: "last.md", Content: "b"}}
	saved := make(chan error, 1)
	go func() { saved <- writer.Save(agent) }()
	select {
	case <-entered:
	case <-time.After(3 * time.Second):
		close(release)
		t.Fatal("save did not acquire lock")
	}
	read := make(chan Agent, 1)
	go func() { got, _ := reader.Get("review"); read <- got }()
	select {
	case <-read:
		close(release)
		t.Fatal("read during save")
	case <-time.After(100 * time.Millisecond):
	}
	close(release)
	if err := <-saved; err != nil {
		t.Fatal(err)
	}
	if got := <-read; !agentHasFilePath(got, "first.md") || !agentHasFilePath(got, "last.md") {
		t.Fatalf("mixed revision: %+v", got.Files)
	}
}
