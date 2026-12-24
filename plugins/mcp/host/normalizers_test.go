package mcp

import (
	"encoding/json"
	"math"
	"strconv"
	"strings"
	"testing"

	"github.com/cocofhu/grasp/internal/plugintest"
)

func TestAsBool(t *testing.T) {
	if !asBool(true) || !asBool("true") || !asBool("1") || asBool("no") || asBool(3) {
		t.Error("asBool wrong")
	}
}

func TestExactJSONInt(t *testing.T) {
	for raw, want := range map[json.Number]int{
		"2.0": 2, "2e1": 20, "8E+3": 8000, "0.08e5": 8000,
		"200.000e-2": 2, "-2.50e1": -25, "0e999999999999999999999": 0,
		json.Number(strconv.Itoa(math.MaxInt) + ".0"):           math.MaxInt,
		json.Number(strconv.Itoa(math.MinInt) + "0e-1"):         math.MinInt,
		json.Number("2" + strings.Repeat("0", 1024) + "e-1024"): 2,
	} {
		if got, err := exactJSONInt(raw); err != nil || got != want {
			t.Errorf("integer %s = %d, %v, want %d", raw, got, err, want)
		}
	}
	for _, raw := range []json.Number{
		"2.0000000000000000001", "79999999999999999999e-16", "2e-1",
		"9223372036854775808.0", "-9223372036854775809.0", "1e1000000000",
		"1e9223372036854775807", "1e-9223372036854775808", "1e999999999999999999999",
	} {
		if got, err := exactJSONInt(raw); err == nil {
			t.Errorf("accepted %s as %d", raw, got)
		}
	}
}

func TestRPCNumericLimitsAndPreviewPorts(t *testing.T) {
	const id = "current"
	h := newToolHost(nil)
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
	reader := &referenceFake{}
	h.SetConversationHistoryProvider(reader)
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
