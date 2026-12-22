package reference

import (
	"testing"

	"github.com/cocofhu/grasp/internal/conversationwire"
	"github.com/cocofhu/grasp/kernel/registry"
	"github.com/cocofhu/grasp/plugins/reference/api"
	"github.com/cocofhu/grasp/plugins/reference/testdata/referencetest"
)

func TestSourceContributedThroughConstructor(t *testing.T) {
	referencetest.RunContractTests(t, func(actions api.Actions) api.Entry {
		install := func(_ *registry.Host) ([]api.Contribution, error) {
			return []api.Contribution{{Kind: "test-source", Entry: api.Entry{Lane: "test-lane", Source: actions, Key: api.ScopedKey}}}, nil
		}
		h, err := registry.Load(Plugin(install))
		if err != nil {
			t.Fatal(err)
		}
		service, ok := conversationwire.ReferenceProvider.Get(h)
		if !ok {
			t.Fatal("missing reference service")
		}
		entry, ok := service.(*module).registry.Lookup("test-source")
		if !ok {
			t.Fatal("missing source")
		}
		return entry
	})
}

func TestUnknownSourceCannotFallBackToAnotherProvider(t *testing.T) {
	m := &module{}
	if _, err := m.Read(t.Context(), conversationwire.ReferenceReadRequest{}); err == nil {
		t.Fatal("accepted unknown source")
	}
	if d := m.Describe(t.Context(), conversationwire.ReferenceDisplayRequest{}); d.Text != "" || d.GitHubGuide {
		t.Fatal(d)
	}
}
