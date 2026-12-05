package mcp

import (
	"encoding/json"
	"testing"
	"unicode"

	"github.com/cocofhu/grasp/internal/lang"
)

func hasHan(s string) bool {
	for _, r := range s {
		if unicode.Is(unicode.Han, r) {
			return true
		}
	}
	return false
}

// An English Agent gets every tool list, result and error in English: denials,
// argument errors, product validation errors and successes alike.
func TestEnglishAgentGetsEnglishToolText(t *testing.T) {
	h := NewHost(&memStore{})
	runID := "r-en"
	tok := grantScope(h, runID)
	tc := func(name, argsJSON string) string {
		return `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"` + name + `","arguments":` + argsJSON + `}}`
	}
	check := func(name, argsJSON string, wantErr bool) {
		t.Helper()
		txt, isErr := toolText(t, call(t, h, runID, tok, tc(name, argsJSON)))
		if isErr != wantErr {
			t.Errorf("%s %s: isError=%v, want %v: %s", name, argsJSON, isErr, wantErr, txt)
		}
		if hasHan(txt) {
			t.Errorf("%s %s: Chinese in an English Agent's result: %s", name, argsJSON, txt)
		}
	}

	h.SetActiveNode(runID, "clarify", capsClarify, lang.EN)
	list := call(t, h, runID, tok, `{"jsonrpc":"2.0","id":1,"method":"tools/list"}`)
	if raw, _ := json.Marshal(list); hasHan(string(raw)) {
		t.Errorf("tools/list carries Chinese for an English Agent")
	}
	check("ask_question", `{"questions":[]}`, true)
	check("ask_question", `{"questions":[{"prompt":"Which one?","options":["A","B"]}]}`, false)
	check("set_clarified_requirement", `{"title":"Login"}`, true)
	check("set_plan", `{}`, true)
	check("set_plan", `{"goals":[{"title":"Build it","subgoals":[{"title":"Page"}]}]}`, false)
	check("set_plan", `{"goals":[{"title":""}]}`, true)
	check("update_plan_status", `{"id":"g1","status":"done"}`, true)
	check("set_preview", `{}`, true)
	check("set_artifact_preview", `{"name":"missing.md"}`, true)
	check("write_artifact", `{"name":"preflight.json","content":"{}"}`, true)
	check("set_root_cause", `{}`, true)
	check("list_run_history", `{}`, true)

	h.SetActiveNode(runID, "pf", capsPreflight, lang.EN)
	check("ask_form", `{"fields":[]}`, true)
	check("ask_form", `{"fields":[{"name":"db","label":"Database","type":"url"}]}`, false)
	check("set_preflight", `{"summary":"","confirmed":true}`, true)
	check("set_preflight", `{"summary":"ready","confirmed":true,"fields":[{"name":"db","value":"x","source":"phone"}]}`, true)
	check("set_preflight", `{"summary":"ready","confirmed":true}`, false)
	check("set_plan", `{}`, true)
}
