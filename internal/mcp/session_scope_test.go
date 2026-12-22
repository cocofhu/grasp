package mcp

import (
	"github.com/cocofhu/grasp/internal/plugintest"
	"strings"
	"testing"

	"github.com/cocofhu/grasp/internal/models"
)

func TestConversationArtifactToolsAndPendingInput(t *testing.T) {
	plugintest.Requires(t, "artifact")
	h := NewHost(&memStore{})
	first, second := grantScope(h, "one"), grantScope(h, "two")
	grants := &models.AgentCapabilities{Tools: []string{"write_artifact", "list_artifacts", "read_artifact"}}
	for _, id := range []string{"one", "two"} {
		h.SetActiveSession(id, grants, "")
	}
	args := map[string]any{"name": "memo.md", "content": "note"}
	if _, failed := h.runTool("one", first, "write_artifact", args); failed {
		t.Fatal("write failed")
	}
	if _, failed := h.runTool("one", first, "write_artifact", map[string]any{}); !failed {
		t.Fatal("unnamed artifact")
	}
	if _, failed := h.runTool("one", first, "write_artifact", map[string]any{"name": "blob.png", "kind": "image"}); !failed {
		t.Fatal("text upload accepted an image")
	}
	for _, name := range []string{"list_artifacts", "read_artifact"} {
		value, failed := h.runTool("one", first, name, args)
		if failed || !strings.Contains(value, map[string]string{"list_artifacts": "memo.md", "read_artifact": "note"}[name]) {
			t.Fatalf("owner read %q", value)
		}
		other, failed := h.runTool("two", second, name, args)
		if strings.Contains(other, "memo.md") || strings.Contains(other, "note") || failed != (name == "read_artifact") {
			t.Fatalf("foreign conversation: %q", other)
		}
	}
	if _, err := h.ListArtifacts("one", second); err == nil {
		t.Fatal("foreign token listed artifacts")
	}
	if _, err := h.ReadArtifact("one", second, "memo.md"); err == nil {
		t.Fatal("foreign token read artifacts")
	}
	if _, err := h.WriteArtifact("one", second, "memo.md", "overwrite", ""); err == nil {
		t.Fatal("foreign token changed an artifact")
	}
	h.SetPendingForms("one", []models.ReactForm{{}})
	h.SetPendingQuestions("one", []models.ReactQuestion{{}})
	if len(h.TakePendingForms("two")) != 0 || len(h.TakePendingQuestions("two")) != 0 {
		t.Fatal("crossed sessions")
	}
	if len(h.TakePendingForms("one")) != 1 || len(h.TakePendingQuestions("one")) != 1 {
		t.Fatal("lost pending input")
	}
	if len(h.TakePendingForms("one")) != 0 || len(h.TakePendingQuestions("one")) != 0 {
		t.Fatal("stale pending input")
	}
}
