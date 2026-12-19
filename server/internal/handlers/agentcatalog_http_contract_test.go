package handlers_test

import (
	"bytes"
	"encoding/hex"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	auth "github.com/cocofhu/grasp/internal/identity/httpapi"
)

func TestM4AgentcatalogHTTPContract(t *testing.T) {
	hn := newHarness(t)
	contract := newM4HTTPContract(t, hn)
	const (
		agents  = "/api/agents"
		item    = "/api/agents/reviewer"
		renamed = "/api/agents/review"
		shared  = "/api/installation/shared-agent-config"
	)

	anonymous := httptest.NewRecorder()
	hn.r.ServeHTTP(anonymous, httptest.NewRequest(http.MethodGet, agents, nil))
	contract.record("anonymous", anonymous, http.StatusUnauthorized)
	crossSite := httptest.NewRequest(http.MethodPut, shared, strings.NewReader("{}"))
	crossSite.Header.Set("Sec-Fetch-Site", "cross-site")
	crossSite.AddCookie(&http.Cookie{Name: auth.CookieName, Value: hn.cookie})
	rejected := httptest.NewRecorder()
	hn.r.ServeHTTP(rejected, crossSite)
	contract.record("cross_site_update", rejected, http.StatusForbidden)

	contract.request("empty_agents", http.MethodGet, agents, nil, http.StatusOK)
	contract.request("missing_agent", http.MethodGet, item, nil, http.StatusNotFound)
	contract.request("malformed_create", http.MethodPost, agents, 1, http.StatusBadRequest)
	contract.request("bad_template", http.MethodPost, agents, map[string]any{"name": "reviewer", "templateId": "missing"}, http.StatusBadRequest)
	contract.request("empty_after_rejected_create", http.MethodGet, agents, nil, http.StatusOK)
	create := map[string]any{
		"name": "reviewer", "inheritModel": false, "acpBackend": "opencode",
		"files": []map[string]string{{"path": "AGENTS.md", "content": "Original instructions\n"}},
	}
	contract.request("create_agent", http.MethodPost, agents, create, http.StatusCreated)
	contract.request("duplicate_create", http.MethodPost, agents, create, http.StatusConflict)
	contract.request("read_created", http.MethodGet, item, nil, http.StatusOK)
	contract.request("create_second", http.MethodPost, agents, map[string]any{"name": "analyst", "inheritModel": false, "acpBackend": "opencode"}, http.StatusCreated)
	contract.request("sorted_agents", http.MethodGet, agents, nil, http.StatusOK)

	contract.request("rename_missing", http.MethodPost, "/api/agents/missing/rename", map[string]any{"name": "other"}, http.StatusNotFound)
	contract.request("rename_taken", http.MethodPost, item+"/rename", map[string]any{"name": "analyst"}, http.StatusConflict)
	contract.request("rename_unchanged", http.MethodPost, item+"/rename", map[string]any{"name": "reviewer"}, http.StatusOK)
	contract.request("rename_agent", http.MethodPost, item+"/rename", map[string]any{"name": "review"}, http.StatusOK)
	contract.request("old_name_missing", http.MethodGet, item, nil, http.StatusNotFound)
	contract.request("read_renamed", http.MethodGet, renamed, nil, http.StatusOK)
	contract.request("delete_agent", http.MethodDelete, renamed, nil, http.StatusOK)
	contract.request("delete_already_missing", http.MethodDelete, renamed, nil, http.StatusOK)
	contract.request("list_after_delete", http.MethodGet, agents, nil, http.StatusOK)

	contract.request("role_templates", http.MethodGet, "/api/agent-teams/templates", nil, http.StatusOK)
	contract.request("mcp_presets", http.MethodGet, "/api/mcp-presets", nil, http.StatusOK)
	contract.request("empty_shared", http.MethodGet, shared, nil, http.StatusOK)
	contract.request("bad_shared_body", http.MethodPut, shared, 1, http.StatusBadRequest)
	contract.request("backend_without_binding", http.MethodPut, shared, map[string]any{"acpBackend": "unknown"}, http.StatusOK)
	sharedBody := map[string]any{
		"acpBackend": "opencode",
		"layout":     map[string]string{"configRoot": "/root/config"},
		"env":        map[string]string{"EDITOR": "example"},
		"files":      []map[string]string{{"path": "AGENTS.md", "content": "Shared instructions\n"}},
		"mcp":        []map[string]string{{"name": "local", "command": "mcp-local"}},
	}
	contract.request("save_shared", http.MethodPut, shared, sharedBody, http.StatusOK)
	contract.request("read_shared", http.MethodGet, shared, nil, http.StatusOK)
	contract.request("reject_shared_secret", http.MethodPut, shared, map[string]any{
		"env": map[string]string{"ANTHROPIC_API_KEY": "fake-secret"},
	}, http.StatusBadRequest)
	contract.request("shared_after_rejected_write", http.MethodGet, shared, nil, http.StatusOK)
	hn.h.SharedAgent = nil
	contract.request("read_shared_unavailable", http.MethodGet, shared, nil, http.StatusNotFound)
	contract.request("save_shared_unavailable", http.MethodPut, shared, sharedBody, http.StatusInternalServerError)
	contract.assertGolden("agentcatalog_m4_contract.json")
}

func TestM4AgentcatalogRevisionsHTTPContract(t *testing.T) {
	hn := newHarness(t)
	contract := newM4HTTPContract(t, hn)
	const (
		item = "/api/agents/reviewer"
		revs = item + "/workspace/revisions"
	)
	const missingSHA = "1111111111111111111111111111111111111111"
	contract.request("list_missing_agent", http.MethodGet, revs, nil, http.StatusNotFound)
	contract.request("diff_missing_agent", http.MethodGet, revs+"/"+missingSHA+"/diff", nil, http.StatusNotFound)
	contract.request("restore_missing_agent", http.MethodPost, revs+"/"+missingSHA+"/restore", map[string]string{}, http.StatusNotFound)

	contract.request("create", http.MethodPost, "/api/agents", map[string]any{
		"name": "reviewer", "inheritModel": false, "acpBackend": "opencode",
		"files": []map[string]string{{"path": "AGENTS.md", "content": "Before\n"}},
	}, http.StatusCreated)
	contract.request("list_without_sidecar", http.MethodGet, revs, nil, http.StatusOK)
	contract.request("reject_bad_save", http.MethodPut, item, map[string]any{
		"inheritModel": false, "acpBackend": "opencode",
		"language": "fr",
		"files":    []map[string]string{{"path": "AGENTS.md", "content": "Do not write"}},
	}, http.StatusBadRequest)
	contract.request("list_after_rejected_save", http.MethodGet, revs, nil, http.StatusOK)
	contract.request("read_after_rejected_save", http.MethodGet, item, nil, http.StatusOK)
	started := time.Now().Truncate(time.Second)
	contract.request("save", http.MethodPut, item, map[string]any{
		"inheritModel": false, "acpBackend": "opencode",
		"language": "en", "reason": " edit instructions ",
		"files": []map[string]string{{"path": "AGENTS.md", "content": "After\n"}},
	}, http.StatusOK)
	history := contract.request("list_after_save", http.MethodGet, revs, nil, http.StatusOK).(map[string]any)["revisions"].([]any)
	if len(history) != 2 {
		t.Fatalf("expected studio revision and baseline, got %#v", history)
	}
	edit, baseline := history[0].(map[string]any), history[1].(map[string]any)
	editSHA := m4AgentRevisionSHA(t, edit, "sha")
	baselineSHA := m4AgentRevisionSHA(t, baseline, "sha")
	if edit["parentSha"] != baselineSHA {
		t.Fatalf("edit parent = %v, want %s", edit["parentSha"], baselineSHA)
	}
	revisionLabels := map[string]string{editSHA: "<edit-sha>", baselineSHA: "<baseline-sha>"}
	m4NormalizeAgentRevisions(t, history, revisionLabels, started)
	diff := contract.request("diff_edit", http.MethodGet, revs+"/"+editSHA+"/diff", nil, http.StatusOK).(map[string]any)
	if diff["sha"] != editSHA || !strings.HasSuffix(diff["diff"].(string), "-Before\n+After") {
		t.Fatalf("unexpected studio diff: %#v", diff)
	}
	diff["sha"] = revisionLabels[editSHA]
	contract.request("diff_missing_revision", http.MethodGet, revs+"/"+missingSHA+"/diff", nil, http.StatusNotFound)
	contract.request("restore_missing_revision", http.MethodPost, revs+"/"+missingSHA+"/restore", map[string]string{}, http.StatusNotFound)
	contract.request("restore_bad_body", http.MethodPost, revs+"/"+baselineSHA+"/restore", 1, http.StatusBadRequest)
	restored := contract.request("restore", http.MethodPost, revs+"/"+baselineSHA+"/restore", map[string]string{"reason": " revert instructions "}, http.StatusOK).(map[string]any)
	restoredSHA := m4AgentRevisionSHA(t, restored, "sha")
	if _, exists := revisionLabels[restoredSHA]; exists {
		t.Fatalf("restore returned existing SHA %s", restoredSHA)
	}
	revisionLabels[restoredSHA] = "<restored-sha>"
	restored["sha"] = revisionLabels[restoredSHA]
	history = contract.request("list_after_restore", http.MethodGet, revs, nil, http.StatusOK).(map[string]any)["revisions"].([]any)
	if len(history) != 3 || history[0].(map[string]any)["sha"] != restoredSHA || history[0].(map[string]any)["parentSha"] != editSHA {
		t.Fatalf("unexpected restore history: %#v", history)
	}
	changes := history[0].(map[string]any)["changes"].([]any)
	if len(changes) != 1 || changes[0].(map[string]any)["path"] != baselineSHA {
		t.Fatalf("revision should record the restored SHA %s, got %#v", baselineSHA, changes)
	}
	changes[0].(map[string]any)["path"] = revisionLabels[baselineSHA]
	m4NormalizeAgentRevisions(t, history, revisionLabels, started)
	contract.request("read_restored", http.MethodGet, item, nil, http.StatusOK)
	contract.assertGolden("agentcatalog_revisions_m4_contract.json")
}

func m4AgentRevisionSHA(t *testing.T, body map[string]any, field string) string {
	t.Helper()
	raw, ok := body[field].(string)
	sha, err := hex.DecodeString(raw)
	if !ok || err != nil || len(sha) != 20 || bytes.Equal(sha, make([]byte, 20)) {
		t.Fatalf("invalid revision %s: %#v", field, body[field])
	}
	return raw
}

func m4NormalizeAgentRevisions(t *testing.T, history []any, labels map[string]string, started time.Time) {
	t.Helper()
	for _, revision := range history {
		row := revision.(map[string]any)
		for _, field := range []string{"sha", "parentSha"} {
			if _, exists := row[field]; !exists && field == "parentSha" {
				continue
			}
			sha := m4AgentRevisionSHA(t, row, field)
			label, known := labels[sha]
			if !known {
				t.Fatalf("unexpected revision %s: %s", field, sha)
			}
			row[field] = label
		}
		stamp, err := time.Parse(time.RFC3339, row["createdAt"].(string))
		if err != nil || stamp.Before(started) || stamp.After(time.Now()) {
			t.Fatalf("unexpected revision timestamp %v", row["createdAt"])
		}
		row["createdAt"] = "<git-commit-time>"
	}
}

func TestCreateAgentPreservesExplicitEmptyGrants(t *testing.T) {
	hn := newHarness(t)
	for _, template := range []string{"", "clarify"} {
		name := "empty" + template
		w := hn.do(http.MethodPost, "/api/agents", map[string]any{
			"name": name, "inheritModel": false, "acpBackend": "cursor", "templateId": template,
			"mcp": []any{}, "capabilities": map[string]any{"tools": []string{}},
		})
		if w.Code != http.StatusCreated {
			t.Fatalf("create %s: %d %s", name, w.Code, w.Body)
		}
		agent, ok := hn.h.Agents.Get(name)
		if !ok || len(agent.MCP) != 0 || agent.Capabilities == nil || len(agent.Capabilities.Tools) > 0 {
			t.Fatalf("unexpected grants for %s: %+v", name, agent)
		}
	}
}
