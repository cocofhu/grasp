package mcp

import (
	"encoding/json"
	"testing"
	"unicode"
)

func hasHan(s string) bool {
	for _, r := range s {
		if unicode.Is(unicode.Han, r) {
			return true
		}
	}
	return false
}

// Agents get every tool list, result and error in English: denials,
// argument errors, product validation errors and successes alike.
func TestEnglishAgentGetsEnglishToolText(t *testing.T) {
	var saved interactionRecorder
	h := saved.host(&memStore{})
	sessionID := "r-en"
	tok := grantScope(h, sessionID)
	tc := func(name, argsJSON string) string {
		return `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"` + name + `","arguments":` + argsJSON + `}}`
	}
	check := func(name, argsJSON string, wantErr bool) {
		t.Helper()
		txt, isErr := toolText(t, call(t, h, sessionID, tok, tc(name, argsJSON)))
		if isErr != wantErr {
			t.Errorf("%s %s: isError=%v, want %v: %s", name, argsJSON, isErr, wantErr, txt)
		}
		if hasHan(txt) {
			t.Errorf("%s %s: Chinese in an English Agent's result: %s", name, argsJSON, txt)
		}
	}

	h.SetActiveSession(sessionID, capsClarify)
	list := call(t, h, sessionID, tok, `{"jsonrpc":"2.0","id":1,"method":"tools/list"}`)
	if raw, _ := json.Marshal(list); hasHan(string(raw)) {
		t.Errorf("tools/list carries Chinese for an English Agent")
	}
	check("ask_question", `{"questions":[]}`, true)
	check("ask_question", `{"questions":[{"prompt":"Which one?","options":[]}]}`, true)
	check("ask_question", `{"questions":[{"prompt":"Which one?","options":["A",42]}]}`, true)
	check("ask_question", `{"questions":[{"prompt":"Which one?","options":["A","B"]}]}`, false)
	check("set_preview", `{}`, true)
	check("pin_artifact", `{"artifact_id":"missing"}`, true)
	check("register_artifact", `{"name":"preflight.json","content":"{}"}`, true)

	h.SetActiveSession(sessionID, capsClarify)
	check("ask_form", `{"fields":[]}`, true)
	check("ask_form", `{"fields":[{"name":"db","label":"Database","type":"password"}]}`, true)
	check("ask_form", `{"fields":[{"name":"db","label":"Database","type":"url"}]}`, false)
	if saved.calls != 2 || saved.questions != nil || len(saved.forms) != 1 {
		t.Fatalf("expected only one write per valid call, got %+v", saved)
	}
}
