package plugintest_test

import (
	"encoding/json"
	"os"
	"testing"

	wire "github.com/cocofhu/grasp/internal/conversationwire"
	"github.com/cocofhu/grasp/internal/plugintest"
	"github.com/cocofhu/grasp/kernel/registry"
)

func TestGuideProduct(t *testing.T) {
	for _, plugin := range plugintest.Plugins() {
		if plugin.Name() != "reference" {
			continue
		}
		host, err := registry.Load(plugin)
		if err != nil {
			t.Fatal(err)
		}
		checkGuide(t, wire.BindReferences(host))
		return
	}
	t.Fatal("missing reference plugin")
}

func checkGuide(t *testing.T, service wire.ReferenceService) {
	ctx := t.Context()
	scope := wire.ReferenceScope{UserID: "member", SessionID: "chat"}
	result, err := service.Search(ctx, scope, wire.ReferenceSearchQuery{Lane: "x_guide", Query: "workspace"})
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
	input := []wire.ReferenceInput{{Kind: "x_guide", Target: "onboarding"}}
	if _, err := service.Prepare(ctx, wire.ReferenceScope{}, input); err == nil {
		t.Fatal("accepted anonymous selection")
	}
	refs, err := service.Prepare(ctx, scope, append(input, input...))
	if err != nil || len(refs) != 1 || refs[0].ID == "" {
		t.Fatalf("guide selection: %+v %v", refs, err)
	}
	ref := service.Pin(ctx, scope, refs)[0]
	page, err := service.Read(ctx, wire.ReferenceReadRequest{Reference: ref, SessionID: scope.SessionID})
	if err != nil || page.Ref != ref.ID || page.HistoryVersion != "v1" || page.Summary != "Choose a project before starting a conversation." {
		t.Fatalf("guide read: %+v %v", page, err)
	}
	if text := service.Describe(ctx, wire.ReferenceDisplayRequest{Reference: ref}).Text; text != "Workspace quick start" {
		t.Fatalf("guide description: %q", text)
	}
}
