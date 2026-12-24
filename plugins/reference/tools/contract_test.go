package tools

import (
	"context"
	"errors"
	"testing"

	"github.com/cocofhu/grasp/kernel/i18n"
	toolapi "github.com/cocofhu/grasp/plugins/agent/api/tool"
	mcpapi "github.com/cocofhu/grasp/plugins/mcp/api"
	"github.com/cocofhu/grasp/plugins/mcp/toolregtest"
	referencemsg "github.com/cocofhu/grasp/plugins/reference/messages"
)

type referenceHost struct {
	Host
	t *testing.T
}

func (h referenceHost) HistoryRequest(map[string]any) (mcpapi.HistoryRequest, error) {
	return mcpapi.HistoryRequest{}, nil
}

func (h referenceHost) LookupAttached(ctx context.Context, session, token, ref string) (mcpapi.Attached, error) {
	if ctx.Err() != nil || session != "fixture-session" || token != "fixture-scope" || ref != "sample" {
		h.t.Error("reference invocation lost its scope")
	}
	return mcpapi.Attached{}, errors.New("fixture")
}

func TestProviderContract(t *testing.T) {
	tools := Bind(referenceHost{t: t}, Inputs{})
	toolregtest.CheckDeclarations(t, tools)
	text, failed := tools[0].Call(t.Context(), toolapi.Invocation{SessionID: "fixture-session", Token: "fixture-scope", Arguments: map[string]any{"ref": "sample"}})
	if !failed || text != "read_reference failed: fixture" {
		t.Fatalf("read_reference returned %q, %v", text, failed)
	}
}

func TestReadReferenceUsesPluginCatalog(t *testing.T) {
	for _, l := range []i18n.Tag{i18n.EN, i18n.ZH} {
		got := declareReadReference(l, referencemsg.ReadHelp{})["description"]
		if want := i18n.Text(l, referencemsg.ToolReadReferenceDescription, nil); got != want || want == "" {
			t.Errorf("%s description = %q, want %q", l, got, want)
		}
	}
}
