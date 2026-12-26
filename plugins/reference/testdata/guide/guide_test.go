package plugintest_test

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"testing"

	"github.com/cocofhu/grasp/internal/databasetest"
	"github.com/cocofhu/grasp/internal/plugintest"
	"github.com/cocofhu/grasp/kernel/i18n"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/chatref"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/message"
)

func TestGuideProduct(t *testing.T) {
	if !plugintest.Selected("reference/guide") {
		t.Fatal("missing reference guide")
	}
	ctx := t.Context()
	scope := chatref.ReferenceScope{UserID: "member", SessionID: "chat"}
	var inputs plugintest.NodeInputs
	var ref chatref.Reference
	inputs.UseAttachmentLookup(func(_ context.Context, _ i18n.Tag, session, id string) (chatref.Reference, error) {
		if session != scope.SessionID || id == "" || id != ref.ID {
			return chatref.Reference{}, errors.New("unknown reference")
		}
		return ref, nil
	})
	product := plugintest.AssembleWithNodeInputs(t, databasetest.TemporarySQLite(t), inputs)
	service := product.References
	result, err := product.Searcher().SearchLaunchReferences(ctx, scope.UserID, "", nil, chatref.ReferenceSearchQuery{Lane: "x_guide", Query: "workspace"})
	if err != nil || result.Total == nil || *result.Total != 1 {
		t.Fatalf("guide search: %+v %v", result, err)
	}
	data, err := json.Marshal(result)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile("../../web/src/plugins/guide-result.json", data, 0o600); err != nil {
		t.Fatal(err)
	}
	input := []chatref.ReferenceInput{{Kind: "x_guide", Target: "onboarding"}}
	if _, err := service.Prepare(ctx, chatref.ReferenceScope{}, input); err == nil {
		t.Fatal("accepted anonymous selection")
	}
	refs, err := service.Prepare(ctx, scope, append(input, input...))
	if err != nil || len(refs) != 1 || refs[0].ID == "" {
		t.Fatalf("guide selection: %+v %v", refs, err)
	}
	ref = service.Pin(ctx, scope, refs)[0]
	page, err := product.Reader().ReadAttached(ctx, scope.SessionID, ref.ID, message.ConversationHistoryRequest{})
	if err != nil || page.Ref != ref.ID || page.HistoryVersion != "v1" || page.Summary != "Choose a project before starting a conversation." {
		t.Fatalf("guide read: %+v %v", page, err)
	}
	if text := service.Describe(ctx, chatref.ReferenceDisplayRequest{Reference: ref}).Text; text != "Workspace quick start" {
		t.Fatalf("guide description: %q", text)
	}
}
