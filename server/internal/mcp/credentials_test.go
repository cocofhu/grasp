package mcp

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/cocofhu/grasp/internal/lang"
	"github.com/cocofhu/grasp/internal/models"
	"github.com/cocofhu/grasp/internal/textutil"
)

type brokerFake struct {
	runID, nodeID, id string
	err               error
}

func (f *brokerFake) ListAgentCredentials(runID, nodeID string, _ lang.Tag) ([]AgentCredential, error) {
	f.runID, f.nodeID = runID, nodeID
	return []AgentCredential{{ID: "cred-1", Name: "Admin", Kind: "login", Scope: "workspace"}}, f.err
}

func (f *brokerFake) UseAgentCredential(_ context.Context, runID, nodeID, id string, _ lang.Tag) (CredentialUse, error) {
	f.runID, f.nodeID, f.id = runID, nodeID, id
	return CredentialUse{ID: id, Name: "Admin", Kind: "login", Files: []string{"~/.grasp/credentials/1.json"}, Usage: "read the file"}, f.err
}

func (f *brokerFake) AgentCredentialTOTP(runID, nodeID, id string) (string, int, error) {
	f.runID, f.nodeID, f.id = runID, nodeID, id
	return "123456", 17, f.err
}

func listedToolNames(h *Host, runID string) map[string]bool {
	out := map[string]bool{}
	for _, t := range h.listedTools(runID) {
		name, _ := t["name"].(string)
		out[name] = true
	}
	return out
}

func TestCredentialToolsListing(t *testing.T) {
	h := NewHost(&memStore{})
	solo := models.SoloArtifactRunPrefix + "s1-x"
	h.SetActiveNode(solo, "solo", &models.AgentCapabilities{Interaction: models.InteractionAuto}, lang.ZH)
	h.SetActiveNode("run-1", "impl", &models.AgentCapabilities{Interaction: models.InteractionAuto}, lang.ZH)
	h.SetActiveNode("run-2", "impl", &models.AgentCapabilities{Interaction: models.InteractionAuto, Tools: []string{models.ToolUseCredentials}}, lang.ZH)
	if listedToolNames(h, solo)[useCredentialTool] {
		t.Fatal("listed without a broker")
	}
	h.SetCredentialBroker(&brokerFake{})
	for runID, want := range map[string]bool{solo: true, "run-1": false, "run-2": true, "run-unknown": false} {
		names := listedToolNames(h, runID)
		for _, tool := range []string{listCredentialsTool, useCredentialTool, getTOTPTool} {
			if names[tool] != want {
				t.Fatalf("%s lists %s = %v, want %v", runID, tool, names[tool], want)
			}
		}
	}
	if (&models.AgentCapabilities{Interaction: models.InteractionAuto, Tools: []string{models.ToolUseCredentials}}).Validate(func(string) bool { return true }) != nil {
		t.Fatal("use_credentials is not grantable")
	}
}

func TestCredentialToolsDispatch(t *testing.T) {
	h := NewHost(&memStore{})
	fake := &brokerFake{}
	h.SetCredentialBroker(fake)
	solo := models.SoloArtifactRunPrefix + "s1-x"
	token := grantScope(h, solo)
	h.SetActiveNode(solo, "solo", &models.AgentCapabilities{Interaction: models.InteractionAuto}, lang.ZH)
	other := grantScope(h, "run-1")
	h.SetActiveNode("run-1", "impl", &models.AgentCapabilities{Interaction: models.InteractionAuto}, lang.ZH)

	text, failed := h.runTool(solo, token, listCredentialsTool, nil)
	var list struct {
		Credentials []AgentCredential `json:"credentials"`
	}
	if failed || json.Unmarshal([]byte(text), &list) != nil || len(list.Credentials) != 1 || fake.nodeID != "solo" {
		t.Fatalf("list = %s", text)
	}
	text, failed = h.runTool(solo, token, useCredentialTool, map[string]any{"id": " cred-1 "})
	if failed || fake.id != "cred-1" || !strings.Contains(text, "credentials/1.json") {
		t.Fatalf("use = %s", text)
	}
	text, failed = h.runTool(solo, token, getTOTPTool, map[string]any{"id": "cred-1"})
	if failed || !strings.Contains(text, `"code":"123456"`) || !strings.Contains(text, `"validSeconds":17`) {
		t.Fatalf("totp = %s", text)
	}
	for _, tc := range []struct {
		runID, token, tool string
		args               map[string]any
		want               string
	}{
		{solo, "wrong", useCredentialTool, map[string]any{"id": "cred-1"}, ErrUnauthorized.Error()},
		{solo, token, useCredentialTool, nil, "id is required"},
		{solo, token, useCredentialTool, map[string]any{"id": "cred-1", "path": "/etc"}, "unsupported argument"},
		{solo, token, listCredentialsTool, map[string]any{"id": "x"}, "unsupported argument"},
		{"run-1", other, useCredentialTool, map[string]any{"id": "cred-1"}, "unknown tool"},
	} {
		if text, failed := h.runTool(tc.runID, tc.token, tc.tool, tc.args); !failed || !strings.Contains(text, tc.want) {
			t.Fatalf("%s %v = %s, want %q", tc.tool, tc.args, text, tc.want)
		}
	}
	fake.err = errors.New("凭据不存在")
	if text, failed := h.runTool(solo, token, useCredentialTool, map[string]any{"id": "cred-1"}); !failed || text != "use_credential failed: 凭据不存在" {
		t.Fatalf("broker error = %s", text)
	}
}

func TestCredentialToolAuditOmitsTOTP(t *testing.T) {
	h := NewHost(&memStore{})
	h.SetCredentialBroker(&brokerFake{})
	solo := models.SoloArtifactRunPrefix + "s1-x"
	token := grantScope(h, solo)
	h.SetActiveNode(solo, "solo", &models.AgentCapabilities{Interaction: models.InteractionAuto}, lang.ZH)
	var audited []string
	h.SetAuditHook(func(_, _, tool string, args map[string]any, result string, _ bool) {
		audited = append(audited, DescribeMCPAudit(tool, args, result, false).Text+"|"+result)
	})
	resp := call(t, h, solo, token, `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"get_totp","arguments":{"id":"cred-1"}}}`)
	if raw, _ := json.Marshal(resp); !strings.Contains(string(raw), "123456") {
		t.Fatalf("agent did not get the code: %s", raw)
	}
	call(t, h, solo, token, `{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"use_credential","arguments":{"id":"cred-1"}}}`)
	call(t, h, solo, token, `{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"list_credentials","arguments":{}}}`)
	if len(audited) != 3 || strings.Contains(audited[0], "123456") || !strings.HasPrefix(audited[0], "get TOTP code cred-1|") ||
		!strings.HasPrefix(audited[1], "use Agent credential cred-1|") || !strings.HasPrefix(audited[2], "list Agent credentials|") {
		t.Fatalf("audit = %q", audited)
	}
	for _, c := range h.TakeMcpCalls(solo, "solo") {
		if strings.Contains(c.Result, "123456") {
			t.Fatalf("trace keeps the code: %+v", c)
		}
	}
}

func TestMCPTraceMasksCredentialValuesBeforeClipping(t *testing.T) {
	const value = "sample-trace-token"
	textutil.AgentSecretLiterals.Set("trace-test", "Demo", []string{value})
	t.Cleanup(func() { textutil.AgentSecretLiterals.Drop("trace-test") })
	h := NewHost(&memStore{})
	h.SetCredentialBroker(&brokerFake{err: errors.New("service returned " + value)})
	runID := models.SoloArtifactRunPrefix + "trace"
	token := grantScope(h, runID)
	h.SetActiveNode(runID, "solo", nil, lang.EN)
	call(t, h, runID, token, `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"use_credential","arguments":{"id":"sample-trace-token"}}}`)
	calls := h.TakeMcpCalls(runID, "solo")
	if len(calls) != 1 || !strings.Contains(calls[0].Result, "[REDACTED:Demo]") || !strings.Contains(calls[0].Args, "[REDACTED:Demo]") {
		t.Fatalf("recorded calls = %+v", calls)
	}
	prefix := strings.Repeat("a", 1986)
	if got := truncJSON(lang.EN, map[string]string{"id": prefix + value}, 2000); strings.Contains(got, "sample-") {
		t.Fatal("trace clipped the credential before masking it")
	}
}
