package app

import (
	"reflect"
	"testing"

	"github.com/cocofhu/grasp/plugins/agent/catalog/api/clicatalog"
)

func TestSaveAgentWithVcsRecordsEveryChangedFile(t *testing.T) {
	s := NewAgentService(t.TempDir())
	agent := Agent{Name: "multi", AcpBackend: clicatalog.BackendCursor, Files: []AgentFile{
		{Path: "AGENTS.md", Content: "# one"},
		{Path: "notes.md", Content: "first"},
		{Path: "old.md", Content: "gone"},
	}}
	if err := s.Save(agent); err != nil {
		t.Fatal(err)
	}

	agent.Files = []AgentFile{
		{Path: "AGENTS.md", Content: "# two"},
		{Path: "notes.md", Content: "second"},
	}
	shas, err := s.SaveAgentWithVcs(agent, "u", "edit both", true)
	if err != nil {
		t.Fatalf("multi-file save: %v", err)
	}
	if len(shas) != 1 {
		t.Fatalf("revisions = %v; want one revision for one save", shas)
	}

	revs, err := s.vcs.ListRevisions("multi", 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(revs) == 0 || revs[0].SHA != shas[0] {
		t.Fatalf("latest revision = %+v; want %s", revs, shas[0])
	}
	want := []VcsPathChange{
		{Op: VcsPathOpDelete, Path: "old.md"},
		{Op: VcsPathOpWrite, Path: "AGENTS.md"},
		{Op: VcsPathOpWrite, Path: "notes.md"},
	}
	if got := revs[0].Changes; !reflect.DeepEqual(got, want) {
		t.Fatalf("changes = %+v; want %+v", got, want)
	}
	if revs[0].Reason != "edit both" || revs[0].Source != VcsSourceStudio {
		t.Fatalf("revision meta = %+v", revs[0])
	}
	for path, content := range map[string]string{"AGENTS.md": "# two", "notes.md": "second"} {
		if got, err := readWorkspaceFile(s, "multi", path); err != nil || got != content {
			t.Fatalf("%s = %q, %v; want %q", path, got, err, content)
		}
	}
}
