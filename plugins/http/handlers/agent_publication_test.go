package handlers_test

import (
	"strings"
	"testing"

	"github.com/cocofhu/grasp/plugins/agent/catalog/agentcatalogtest"
)

func studioProfileBody(name, content string) map[string]any {
	return map[string]any{"name": name, "acpBackend": "cursor", "env": map[string]string{"MARK": content}, "files": []any{map[string]any{"path": "keep.md", "content": content}}}
}

func TestFailedUpdatePreservesAgent(t *testing.T) {
	h := newHarness(t)
	if w := h.do("POST", "/api/agents", studioProfileBody("writer", "old")); w.Code != 201 {
		t.Fatalf("seed %d %s", w.Code, w.Body.String())
	}
	body := studioProfileBody("writer", "new")
	body["files"] = []any{map[string]any{"path": "a", "content": "partial"}, map[string]any{"path": "a/b", "content": "child"}}
	w := h.do("PUT", "/api/agents/writer", body)
	got := h.do("GET", "/api/agents/writer", nil)
	if w.Code != 400 || (got.Code != 200 || !strings.Contains(got.Body.String(), "keep.md") || strings.Contains(got.Body.String(), "partial") || !strings.Contains(got.Body.String(), `"MARK":"old"`)) {
		t.Fatal("failed save changed the previously committed agent")
	}
}

func TestCreateAgentOnce(t *testing.T) {
	a, b := newHarness(t), newHarness(t)
	root := t.TempDir()
	for _, hn := range []*harness{a, b} {
		hn.routes.Agent.Catalog = agentcatalogtest.New(root)
		hn.r = hn.routes.Router(hn.h, nil)
	}
	start := make(chan struct{})
	type result struct {
		status int
		mark   string
	}
	results := make(chan result, 2)
	for i, h := range []*harness{a, b} {
		go func() {
			<-start
			mark := []string{"first", "second"}[i]
			results <- result{h.do("POST", "/api/agents", studioProfileBody("writer", mark)).Code, mark}
		}()
	}
	close(start)
	winner, other := <-results, <-results
	if winner.status == 409 {
		winner, other = other, winner
	}
	if winner.status != 201 || other.status != 409 {
		t.Fatalf("create status: %d, %d", winner.status, other.status)
	}
	got := a.do("GET", "/api/agents/writer", nil)
	if got.Code != 200 || !strings.Contains(got.Body.String(), `"MARK":"`+winner.mark+`"`) {
		t.Fatalf("winner overwritten: %s", got.Body.String())
	}
}
