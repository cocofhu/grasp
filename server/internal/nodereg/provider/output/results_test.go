package output

import "testing"

func TestResolveOutputResults(t *testing.T) {
	got := resolveOutputResults(map[string]any{
		"results": []any{"{{nodes.a.outputs.plan}}", "{{artifact(\"x.md\")}}"},
	})
	if len(got) != 2 {
		t.Fatalf("results len = %d", len(got))
	}
	if got := resolveOutputResults(map[string]any{"result": "{{nodes.old.outputs.content}}"}); len(got) != 0 {
		t.Fatalf("singular result must be ignored: %v", got)
	}
	if len(resolveOutputResults(map[string]any{})) != 0 {
		t.Fatal("empty config should yield no templates")
	}
}
