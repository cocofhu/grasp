package app

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/cocofhu/grasp/plugins/agent/catalog/api/clicatalog"
	"github.com/cocofhu/grasp/plugins/agent/catalog/api/profile"
)

// commitWorkspaceFile writes rel under the agent workspace and records it as one revision.
func commitWorkspaceFile(t *testing.T, s *AgentService, agent, rel, content, reason string) string {
	t.Helper()
	if err := s.vcs.EnsureBaseline(agent); err != nil {
		t.Fatal(err)
	}
	root, err := s.ensureWorkspaceRoot(agent)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, rel), []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	sha, err := s.vcs.CommitChange(agent, VcsCommitMeta{
		Author: "u", Source: VcsSourceStudio, Reason: reason,
		Changes: []VcsPathChange{{Op: "write", Path: rel}},
	})
	if err != nil {
		t.Fatal(err)
	}
	return sha
}

func readWorkspaceFile(s *AgentService, agent, rel string) (string, error) {
	b, err := os.ReadFile(filepath.Join(s.root, agent, profile.WorkDirName, rel))
	return string(b), err
}

func TestParseVcsMessageReasonSpaces(t *testing.T) {
	subject := formatVcsMessage(VcsCommitMeta{
		Source: VcsSourceStudio, Author: "tester", Reason: "init agents md",
		Changes: []VcsPathChange{{Op: "write", Path: "AGENTS.md"}},
	})
	meta := parseVcsMessage("abc", subject)
	if meta.Reason != "init agents md" {
		t.Fatalf("reason=%q subject=%q", meta.Reason, subject)
	}
}

func TestWorkspaceVcsBaselineAndWrite(t *testing.T) {
	root := t.TempDir()
	s := NewAgentService(root)
	if err := s.Save(Agent{AcpBackend: clicatalog.BackendCursor, Name: "coder"}); err != nil {
		t.Fatal(err)
	}
	if sha := commitWorkspaceFile(t, s, "coder", "AGENTS.md", "# hi", "init agents md"); sha == "" {
		t.Fatal("expected commit sha")
	}
	revs, err := s.vcs.ListRevisions("coder", 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(revs) < 2 {
		t.Fatalf("expected baseline+write, got %d", len(revs))
	}
	if revs[0].Reason != "init agents md" {
		t.Fatalf("latest reason=%q", revs[0].Reason)
	}
	// sidecar git dir must not live under workspace/
	if _, err := os.Stat(filepath.Join(root, "coder", workspaceVcsDirName)); err != nil {
		t.Fatalf("missing sidecar vcs dir: %v", err)
	}
	ws := filepath.Join(root, "coder", profile.WorkDirName)
	if _, err := os.Stat(filepath.Join(ws, workspaceVcsDirName)); err == nil {
		t.Fatal("vcs dir must not be inside workspace")
	}
	if _, err := os.Stat(filepath.Join(ws, ".git")); err == nil {
		t.Fatal("workspace must not contain .git")
	}
}

func TestWorkspaceVcsListWithoutSidecar(t *testing.T) {
	root := t.TempDir()
	s := NewAgentService(root)
	if err := s.Save(Agent{AcpBackend: clicatalog.BackendCursor, Name: "a"}); err != nil {
		t.Fatal(err)
	}
	revs, err := s.vcs.ListRevisions("a", 10)
	if err != nil || len(revs) != 0 {
		t.Fatalf("revs=%v err=%v", revs, err)
	}
	if _, err := os.Stat(filepath.Join(root, "a", workspaceVcsDirName)); err == nil {
		t.Fatal("list must not create sidecar")
	}
	if _, err := s.vcs.DiffRevision("a", "abc"); err != ErrVcsRevisionMiss {
		t.Fatalf("want miss, got %v", err)
	}
}

// A restore without a reason applies and stores no text: the UI labels it
// from its source and the target the restore change names.
func TestWorkspaceVcsRestoreWithoutReason(t *testing.T) {
	s := NewAgentService(t.TempDir())
	if err := s.Save(Agent{AcpBackend: clicatalog.BackendCursor, Name: "a"}); err != nil {
		t.Fatal(err)
	}
	sha := commitWorkspaceFile(t, s, "a", "x.md", "v1", "seed")
	commitWorkspaceFile(t, s, "a", "x.md", "v2", "change")
	if _, err := s.RestoreWorkspaceVcs("a", sha, "u", "  "); err != nil {
		t.Fatal(err)
	}
	if got, _ := readWorkspaceFile(s, "a", "x.md"); got != "v1" {
		t.Fatalf("restore did not apply, got %q", got)
	}
	revs, err := s.vcs.ListRevisions("a", 0)
	if err != nil {
		t.Fatal(err)
	}
	top := revs[0]
	if top.Source != VcsSourceRestore || top.Reason != "" || len(top.Changes) != 1 || !strings.HasPrefix(top.Changes[0].Path, sha) {
		t.Fatalf("restore revision = %+v", top)
	}
}

func TestWorkspaceVcsRestore(t *testing.T) {
	s := NewAgentService(t.TempDir())
	if err := s.Save(Agent{AcpBackend: clicatalog.BackendCursor, Name: "a"}); err != nil {
		t.Fatal(err)
	}
	sha1 := commitWorkspaceFile(t, s, "a", "a.md", "v1", "seed")
	commitWorkspaceFile(t, s, "a", "a.md", "v2", "change")
	if _, err := s.RestoreWorkspaceVcs("a", sha1, "u", "rollback"); err != nil {
		t.Fatal(err)
	}
	got, err := readWorkspaceFile(s, "a", "a.md")
	if err != nil || got != "v1" {
		t.Fatalf("after restore got=%q err=%v", got, err)
	}
}

func TestWorkspaceVcsRenameAgent(t *testing.T) {
	s := NewAgentService(t.TempDir())
	if err := s.Save(Agent{AcpBackend: clicatalog.BackendCursor, Name: "old"}); err != nil {
		t.Fatal(err)
	}
	commitWorkspaceFile(t, s, "old", "f.md", "x", "seed")
	if err := s.Rename("old", "new"); err != nil {
		t.Fatal(err)
	}
	revs, err := s.vcs.ListRevisions("new", 5)
	if err != nil || len(revs) == 0 {
		t.Fatalf("history after rename=%v err=%v", revs, err)
	}
}

func TestWorkspaceVcsDiffRevision(t *testing.T) {
	s := NewAgentService(t.TempDir())
	if err := s.Save(Agent{AcpBackend: clicatalog.BackendCursor, Name: "a"}); err != nil {
		t.Fatal(err)
	}
	sha := commitWorkspaceFile(t, s, "a", "a.md", "hello", "seed")
	diff, err := s.vcs.DiffRevision("a", sha)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(diff, "hello") {
		t.Fatalf("diff missing content: %q", diff)
	}
	if _, err := s.vcs.DiffRevision("a", "not-a-sha"); err != ErrVcsRevisionMiss {
		t.Fatalf("want miss, got %v", err)
	}
}

func TestWorkspaceVcsDeleteAndRestoreDropsExtra(t *testing.T) {
	s := NewAgentService(t.TempDir())
	if err := s.Save(Agent{AcpBackend: clicatalog.BackendCursor, Name: "a"}); err != nil {
		t.Fatal(err)
	}
	sha := commitWorkspaceFile(t, s, "a", "keep.md", "keep", "seed")
	commitWorkspaceFile(t, s, "a", "extra.md", "gone", "add extra")
	if _, err := s.RestoreWorkspaceVcs("a", sha, "u", "rollback extra"); err != nil {
		t.Fatal(err)
	}
	if got, err := readWorkspaceFile(s, "a", "keep.md"); err != nil || got != "keep" {
		t.Fatalf("keep.md=%q err=%v", got, err)
	}
	if _, err := readWorkspaceFile(s, "a", "extra.md"); err == nil {
		t.Fatal("extra.md should be gone after restore")
	}
}

func TestWorkspaceVcsWorksWithoutGitOnPATH(t *testing.T) {
	t.Setenv("PATH", "")
	s := NewAgentService(t.TempDir())
	if err := s.Save(Agent{AcpBackend: clicatalog.BackendCursor, Name: "a"}); err != nil {
		t.Fatal(err)
	}
	sha := commitWorkspaceFile(t, s, "a", "a.md", "v1", "seed")
	commitWorkspaceFile(t, s, "a", "a.md", "v2", "change")
	revs, err := s.vcs.ListRevisions("a", 10)
	if err != nil || len(revs) < 2 {
		t.Fatalf("history=%v err=%v", revs, err)
	}
	diff, err := s.vcs.DiffRevision("a", sha)
	if err != nil || !strings.Contains(diff, "v1") {
		t.Fatalf("diff=%q err=%v", diff, err)
	}
	if _, err := s.RestoreWorkspaceVcs("a", sha, "u", "rollback"); err != nil {
		t.Fatal(err)
	}
	got, err := readWorkspaceFile(s, "a", "a.md")
	if err != nil || got != "v1" {
		t.Fatalf("after restore got=%q err=%v", got, err)
	}
}

func TestDiffAgentFiles(t *testing.T) {
	before := []AgentFile{{Path: "a.md", Content: "1"}, {Path: "b.md", Content: "2"}}
	after := []AgentFile{{Path: "a.md", Content: "1"}, {Path: "c.md", Content: "3"}}
	changes := DiffAgentFiles(before, after)
	if len(changes) != 2 {
		t.Fatalf("changes=%v", changes)
	}
}
