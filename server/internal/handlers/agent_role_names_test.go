package handlers_test

import (
	"net/http"
	"net/url"
	"testing"
)

func TestTemplateLabelsAreOrdinaryAgentNames(t *testing.T) {
	hn := newHarness(t)
	for _, name := range []string{"Clarify", "Implement", "TestReview", "Deliver", "需求澄清", "实现", "测试评审", "交付"} {
		if w := hn.do(http.MethodPost, "/api/agents", map[string]any{"name": name, "acpBackend": "cursor"}); w.Code != http.StatusCreated {
			t.Fatalf("create %s: %d", name, w.Code)
		}
		for _, next := range []string{"scratch", name} {
			if w := hn.do(http.MethodPost, "/api/agents/"+url.PathEscape(name)+"/rename", map[string]any{"name": next}); w.Code != http.StatusOK || !hn.agents.Exists(next) || hn.agents.Exists(name) {
				t.Fatalf("rename %s to %s: %d", name, next, w.Code)
			}
			name = next
		}
		if w := hn.do(http.MethodDelete, "/api/agents/"+url.PathEscape(name), nil); w.Code != http.StatusOK || hn.agents.Exists(name) {
			t.Fatalf("delete %s: %d", name, w.Code)
		}
	}
}
