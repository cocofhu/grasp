package handlers_test

import (
	"net/http"
	"net/url"
	"testing"

	"github.com/cocofhu/grasp/internal/agentcatalog"
	"github.com/cocofhu/grasp/internal/lang"
)

func TestProtectedOnboardingAgentRejectsDeleteAndRename(t *testing.T) {
	hn := newHarness(t)
	names := append(append([]string{}, agentcatalog.CanonicalOnboardingNames(lang.ZH)...), agentcatalog.CanonicalOnboardingNames(lang.EN)...)
	for _, name := range names {
		w := hn.do(http.MethodPost, "/api/agents", map[string]any{"inheritModel": false, "acpBackend": "cursor", "name": name})
		if w.Code != http.StatusCreated {
			t.Fatalf("create %s: %d %s", name, w.Code, w.Body.String())
		}
	}
	for _, name := range names {
		del := hn.do(http.MethodDelete, "/api/agents/"+url.PathEscape(name), nil)
		if del.Code != http.StatusConflict {
			t.Fatalf("delete %s: %d %s", name, del.Code, del.Body.String())
		}
		if !hn.h.Agents.Exists(name) {
			t.Fatalf("%s was deleted", name)
		}
		ren := hn.do(http.MethodPost, "/api/agents/"+url.PathEscape(name)+"/rename", map[string]any{"name": "moved-" + name})
		if ren.Code != http.StatusConflict {
			t.Fatalf("rename %s: %d %s", name, ren.Code, ren.Body.String())
		}
		if !hn.h.Agents.Exists(name) {
			t.Fatalf("%s was renamed", name)
		}
	}

	created := hn.do(http.MethodPost, "/api/agents", map[string]any{"inheritModel": false, "acpBackend": "cursor", "name": "scratch"})
	if created.Code != http.StatusCreated {
		t.Fatalf("create scratch: %d %s", created.Code, created.Body.String())
	}
	onto := hn.do(http.MethodPost, "/api/agents/scratch/rename", map[string]any{"name": "需求澄清"})
	if onto.Code != http.StatusConflict {
		t.Fatalf("rename onto canonical: %d %s", onto.Code, onto.Body.String())
	}
	if !hn.h.Agents.Exists("scratch") || !hn.h.Agents.Exists("需求澄清") {
		t.Fatal("rename onto a canonical name changed agents")
	}
	ok := hn.do(http.MethodPost, "/api/agents/scratch/rename", map[string]any{"name": "still-scratch"})
	if ok.Code != http.StatusOK {
		t.Fatalf("rename custom: %d %s", ok.Code, ok.Body.String())
	}
	deleted := hn.do(http.MethodDelete, "/api/agents/still-scratch", nil)
	if deleted.Code != http.StatusOK {
		t.Fatalf("delete custom: %d %s", deleted.Code, deleted.Body.String())
	}
	if hn.h.Agents.Exists("still-scratch") {
		t.Fatal("custom agent still exists")
	}
}
