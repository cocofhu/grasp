package mcp

import (
	"testing"

	"github.com/cocofhu/grasp/internal/plugintest"
)

func TestRPCNumericLimitsAndPreviewPorts(t *testing.T) {
	const id = "current"
	reader := &referenceFake{}
	h := newToolHostWithHistory(nil, &reader.conversationHistoryFake)
	token := grantScope(h, id)
	invoke := func(name, args string, wantError bool) {
		t.Helper()
		body := `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"` + name + `","arguments":` + args + `}}`
		text, failed := toolText(t, call(t, h, id, token, body))
		if failed != wantError {
			t.Fatalf("%s(%s): failed=%t, result=%s", name, args, failed, text)
		}
	}

	h.SetActiveSession(id, capsHistory)
	h.SetReferenceReader(reader)
	for _, value := range []string{"0", "-1", "51", "2.5", "false", "null", "[]", "{}", "\"abc\"", "\"2\""} {
		invoke("get_history", "{\"limit\":"+value+"}", true)
		if plugintest.Selected("reference") {
			invoke("read_reference", "{\"ref\":\"attached\",\"limit\":"+value+"}", true)
		}
	}
	invoke("get_history", `{"limit":2.0}`, false)
	invoke("get_history", `{"limit":2.0000000000000000001}`, true)
	if reader.conversationHistoryFake.calls != 1 || reader.req.Limit != 2 {
		t.Fatalf("history calls=%d limit=%d", reader.conversationHistoryFake.calls, reader.req.Limit)
	}
	if plugintest.Selected("reference") {
		invoke("read_reference", `{"ref":"attached","limit":2e1}`, false)
		invoke("read_reference", `{"ref":"attached","limit":2.0000000000000000001e1}`, true)
		if reader.calls != 1 || reader.req.Limit != 20 {
			t.Fatalf("reference calls=%d limit=%d", reader.calls, reader.req.Limit)
		}
	}
	h.SetActiveSession(id, capsPreview)
	ops := &fakePreviewOps{name: "sandbox", ok: true, healthy: true}
	h.SetPreviewSandboxOps(ops)
	invoke("set_preview", `{"port":8e3}`, false)
	invoke("set_preview", `{"port":8000.0000000000000000001}`, true)
	if active := activePreviewOrFail(t, h, id); active.Port != 8000 || ops.probes != 1 {
		t.Fatalf("preview port=%d probes=%d", active.Port, ops.probes)
	}
}
