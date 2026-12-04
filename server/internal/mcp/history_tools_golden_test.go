package mcp

import (
	"encoding/json"
	"flag"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"unicode"

	"github.com/cocofhu/grasp/internal/lang"
)

var updateGolden = flag.Bool("update", false, "rewrite testdata golden files")

// historyToolsSnapshot is what an Agent reads about the history tools: their
// tools/list entries and the errors they return before reaching a provider.
func historyToolsSnapshot(t *testing.T, l lang.Tag) string {
	t.Helper()
	h := NewHost(&memStore{})
	tok := grantScope(h, "run-1")
	h.SetActiveNode("run-1", "solo", nil, l)
	unavailable, _ := h.getConversationHistory("run-1", tok, nil)
	noReader, _ := h.readReference("run-1", tok, map[string]any{"ref": "ref-1"})
	_, _, resolveErr := h.ResolveArtifactReference("run-1", tok, "ref-1")
	data, err := json.MarshalIndent(map[string]any{
		"get_history":    conversationHistoryTool(l),
		"read_reference": referenceTool(l),
		"errors":         []string{unavailable, noReader, resolveErr.Error()},
	}, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	return string(data) + "\n"
}

func TestHistoryToolsMatchGolden(t *testing.T) {
	for _, l := range []lang.Tag{lang.ZH, lang.EN} {
		got := historyToolsSnapshot(t, l)
		if l == lang.EN && strings.ContainsFunc(got, func(r rune) bool { return unicode.Is(unicode.Han, r) }) {
			t.Errorf("English history tools contain Chinese:\n%s", got)
		}
		path := filepath.Join("testdata", "history_tools", string(l)+".json")
		if *updateGolden {
			if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(path, []byte(got), 0o644); err != nil {
				t.Fatal(err)
			}
			continue
		}
		want, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		if got != string(want) {
			t.Errorf("history tools differ from %s:\n%s", path, got)
		}
	}
}
