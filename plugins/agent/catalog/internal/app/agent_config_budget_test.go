package app

import (
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/cocofhu/grasp/plugins/agent/catalog/api/clicatalog"
	"github.com/cocofhu/grasp/plugins/agent/catalog/api/profile"
)

func TestAgentConfigBudget(t *testing.T) {
	var b agentConfigBudget
	if err := b.addMetadata(1024); err != nil {
		t.Fatal(err)
	}
	for i := range 128 {
		if err := b.addFile(fmt.Sprintf("skills/doc/%d.txt", i), 512<<10); err != nil {
			t.Fatal(err)
		}
	}
	if b.raw != 64<<20 || b.encoded <= 64<<20 || b.encoded > maxAgentEncodedBytes {
		t.Fatalf("wrong budget %+v", b)
	}
	if err := b.addFile("AGENTS.md", 1); !errors.Is(err, profile.ErrAgentConfigTooLarge) {
		t.Fatal("accepted file above 64 MiB")
	}
	for _, test := range []agentConfigBudget{
		{entries: maxAgentZIPEntries},
		{encoded: maxAgentEncodedBytes - 36}, // even a one-byte file needs padding and escaped name bytes
	} {
		if err := test.addFile("<", 1); !errors.Is(err, profile.ErrAgentConfigTooLarge) {
			t.Fatal("ignored file count or encoded overhead")
		}
	}
}

func TestAgentConfigRejectionBeforePublish(t *testing.T) {
	s := NewAgentService(t.TempDir())
	a := Agent{Name: "notes", AcpBackend: clicatalog.BackendCodex, Files: []AgentFile{{Path: "AGENTS.md", Content: "keep"}}}
	if err := s.Save(a); err != nil {
		t.Fatal(err)
	}
	for i := range maxAgentZIPEntries {
		a.Files = append(a.Files, AgentFile{Path: fmt.Sprintf("skills/doc/%d", i)})
	}
	if _, err := s.SaveAgentWithVcs(a, "tester", "batch", true); !errors.Is(err, profile.ErrAgentConfigTooLarge) {
		t.Fatalf("save: %v", err)
	}
	a.Files = nil
	a.Env = map[string]string{"NOTES": strings.Repeat("x", maxAgentZIPMetadataBytes)}
	if err := s.Save(a); !errors.Is(err, profile.ErrAgentConfigTooLarge) {
		t.Fatalf("metadata: %v", err)
	}
	restored, ok := s.Get(a.Name)
	if !ok || len(restored.Files) != 1 || restored.Files[0].Content != "keep" {
		t.Fatal("overwrote existing files")
	}
	if revs, err := s.vcs.ListRevisions(a.Name, 10); err != nil || len(revs) != 0 {
		t.Fatalf("unexpected revisions %d, %v", len(revs), err)
	}
}
