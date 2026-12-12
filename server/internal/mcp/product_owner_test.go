package mcp

import (
	"encoding/json"
	"testing"

	"github.com/cocofhu/grasp/internal/models"
)

func callProductTool(t *testing.T, h *Host, tok, tool string, args map[string]any) (string, bool) {
	t.Helper()
	body, _ := json.Marshal(map[string]any{
		"jsonrpc": "2.0", "id": 1, "method": "tools/call",
		"params": map[string]any{"name": tool, "arguments": args},
	})
	return toolText(t, call(t, h, "r1", tok, string(body)))
}

var productPlanArgs = map[string]any{"goals": []any{map[string]any{"title": "统一控件高度"}}}

func TestOwnProductWriteStaysOnActiveNode(t *testing.T) {
	store := &memStore{}
	h := NewHost(store)
	tok := grantScope(h, "r1")
	if _, err := store.Save("r1", "plan_old", PlanArtifactName, "json", `{"goals":[]}`); err != nil {
		t.Fatal(err)
	}
	h.SetActiveNode("r1", "plan_new", capsWriting(models.SchemaPlan), "")
	if txt, isErr := callProductTool(t, h, tok, "set_plan", productPlanArgs); isErr {
		t.Fatalf("set_plan: %q", txt)
	}
	if owner := store.node["r1|"+PlanArtifactName]; owner != "plan_new" {
		t.Fatalf("plan node writing its own product must own it, got %q", owner)
	}
}
