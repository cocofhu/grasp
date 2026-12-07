package mcp

import (
	"bytes"
	"encoding/json"
	"os"
	"testing"

	"github.com/cocofhu/grasp/internal/lang"
	"github.com/cocofhu/grasp/internal/models"
)

func TestToolRegistrationRPCContract(t *testing.T) {
	h := NewHost(&memStore{})
	h.SetArtifactFiles(&testFileTools{})
	h.SetConversationHistoryProvider(&conversationHistoryFake{})
	const workflow, solo = "tool-workflow", "solo-tool-registry"
	workflowToken, soloToken := grantScope(h, workflow), grantScope(h, solo)
	h.SetActiveNode(workflow, "active-node", capsPlain, lang.EN)
	h.SetActiveNode(solo, models.SoloNodeID, capsPlain, lang.EN)

	type interaction struct {
		Case     string          `json:"case"`
		Status   int             `json:"status"`
		Response json.RawMessage `json:"response"`
	}
	var transcript []interaction
	invoke := func(label, run, bearer, request string, listing bool) {
		t.Helper()
		status, body := h.ServeRPC(run, bearer, []byte(request))
		if !json.Valid(body) {
			t.Fatalf("%s returned invalid JSON with status %d", label, status)
		}
		if listing {
			var response struct {
				ID     json.RawMessage `json:"id"`
				Result struct {
					Tools []struct {
						Name string `json:"name"`
					} `json:"tools"`
				} `json:"result"`
			}
			if err := json.Unmarshal(body, &response); err != nil || len(response.Result.Tools) == 0 {
				t.Fatalf("%s returned no tools: %v", label, err)
			}
			names := make([]string, 0, len(response.Result.Tools))
			for _, tool := range response.Result.Tools {
				names = append(names, tool.Name)
			}
			body = mustJSON(map[string]any{"id": response.ID, "names": names})
		}
		transcript = append(transcript, interaction{label, status, body})
	}

	invoke("workflow before confirmation", workflow, workflowToken, `{"jsonrpc":"2.0","id":1,"method":"tools/list"}`, true)
	h.SetOutcomeAllowed(workflow, true)
	invoke("workflow after confirmation", workflow, workflowToken, `{"jsonrpc":"2.0","id":2,"method":"tools/list"}`, true)
	invoke("Solo list", solo, soloToken, `{"jsonrpc":"2.0","id":3,"method":"tools/list"}`, true)
	invoke("Solo page call", solo, soloToken, `{"jsonrpc":"2.0","id":4,"method":"tools/call","params":{"name":"page_state"}}`, false)
	invoke("Solo file call", solo, soloToken, `{"jsonrpc":"2.0","id":5,"method":"tools/call","params":{"name":"send_file","arguments":{"path":"report.pdf"}}}`, false)
	invoke("file denied", workflow, "invalid", `{"jsonrpc":"2.0","id":6,"method":"tools/call","params":{"name":"send_file","arguments":{"path":"report.pdf"}}}`, false)
	invoke("unknown tool", workflow, workflowToken, `{"jsonrpc":"2.0","id":"unknown","method":"tools/call","params":{"name":"not_registered"}}`, false)

	got, err := json.MarshalIndent(transcript, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	got = append(got, '\n')
	const golden = "testdata/tool_registration_rpc.json"
	if *updateGolden {
		if err := os.WriteFile(golden, got, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	want, err := os.ReadFile(golden)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, want) {
		t.Fatalf("tool registration RPC transcript changed\n%s", got)
	}
}
