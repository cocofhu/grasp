package tools

import (
	"context"
	"errors"
	"testing"

	"github.com/cocofhu/grasp/kernel/i18n"
	toolapi "github.com/cocofhu/grasp/plugins/agent/api/tool"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/message"
	"github.com/cocofhu/grasp/plugins/mcp/toolregtest"
	referencemsg "github.com/cocofhu/grasp/plugins/reference/messages"
)

type referenceHost struct {
	t *testing.T
}

func (h referenceHost) RequireSession(session, token string) error {
	if session != "fixture-session" || token != "fixture-scope" {
		return errors.New("invalid scope")
	}
	return nil
}

func (h referenceHost) ReadAttached(ctx context.Context, session, ref string, page message.ConversationHistoryRequest) (message.ConversationHistoryPage, error) {
	if ctx.Err() != nil || session != "fixture-session" || ref != "sample" || page.Language != i18n.EN {
		h.t.Error("reference invocation lost its scope")
	}
	return message.ConversationHistoryPage{}, errors.New("fixture")
}

func TestProviderContract(t *testing.T) {
	host := referenceHost{t: t}
	tools := Bind(host, Inputs{Reader: host})
	toolregtest.CheckDeclarations(t, tools)
	call := toolapi.Invocation{SessionID: "fixture-session", Token: "old-scope", Arguments: map[string]any{"ref": "sample"}}
	if text, failed := tools[0].Call(t.Context(), call); !failed || text != "read_reference failed: invalid scope" {
		t.Fatalf("stale bearer: %q, %v", text, failed)
	}
	call.Token = "fixture-scope"
	text, failed := tools[0].Call(t.Context(), call)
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
