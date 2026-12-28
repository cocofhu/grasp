package mcp

import (
	"crypto/sha256"
	"fmt"
	"strings"
	"testing"

	"github.com/cocofhu/grasp/internal/plugintest"
	grantsapi "github.com/cocofhu/grasp/plugins/agent/api/grants"
)

func TestConversationArtifactToolsAndPendingInput(t *testing.T) {
	plugintest.Requires(t, "artifact")
	var saved interactionRecorder
	store := &memStore{}
	h := saved.host(store)
	first, second := grantScope(h, "one"), grantScope(h, "two")
	grants := &grantsapi.AgentCapabilities{Tools: []string{"register_artifact", "list_artifacts", "get_artifact"}}
	for _, id := range []string{"one", "two"} {
		h.SetActiveSession(id, grants)
	}
	args := map[string]any{"name": "memo.md", "content": "note"}
	if _, failed := h.runTool(t.Context(), "one", first, "register_artifact", args); !failed {
		t.Fatal("accepted inline bytes")
	}
	if _, err := store.Save(t.Context(), "one", "memo.md", "markdown", "note"); err != nil {
		t.Fatal(err)
	}
	if _, failed := h.runTool(t.Context(), "one", first, "register_artifact", map[string]any{}); !failed {
		t.Fatal("unnamed artifact")
	}
	if _, failed := h.runTool(t.Context(), "one", first, "register_artifact", map[string]any{"name": "blob.png", "kind": "image"}); !failed {
		t.Fatal("text upload accepted an image")
	}
	args = map[string]any{"artifact_id": "one|memo.md", "revision": 1}
	digest := fmt.Sprintf("%x", sha256.Sum256([]byte("note")))
	for _, name := range []string{"list_artifacts", "get_artifact"} {
		input := args
		if name == "list_artifacts" {
			input = nil
		}
		value, failed := h.runTool(t.Context(), "one", first, name, input)
		if failed || !strings.Contains(value, map[string]string{"list_artifacts": "memo.md", "get_artifact": digest}[name]) {
			t.Fatalf("owner read %q", value)
		}
		other, failed := h.runTool(t.Context(), "two", second, name, input)
		if strings.Contains(other, "memo.md") || strings.Contains(other, "note") || strings.Contains(other, digest) || failed != (name == "get_artifact") {
			t.Fatalf("foreign conversation: %q", other)
		}
	}
	for _, name := range []string{"list_artifacts", "get_artifact", "register_artifact"} {
		if _, failed := h.runTool(t.Context(), "one", second, name, map[string]any{"name": "memo.md", "content": "overwrite"}); !failed {
			t.Fatalf("foreign token authorized %s", name)
		}
	}
	h.SetActiveSession("one", &grantsapi.AgentCapabilities{Tools: []string{"ask_form", "ask_question"}})
	if _, failed := h.runTool(t.Context(), "one", second, "ask_question", map[string]any{"questions": []any{map[string]any{"prompt": "Pick one"}}}); !failed {
		t.Fatal("foreign session accepted")
	}
	if saved.calls != 0 {
		t.Fatal("foreign session wrote prompts")
	}
}
