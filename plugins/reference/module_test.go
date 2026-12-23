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
		in := Inputs{Sources: []api.Contribution{{Kind: "test-source", Entry: api.Entry{Lane: "test-lane", Source: actions, Key: api.ScopedKey}}}}
		out, err := registry.Register(registry.NewHost(), "reference", in, Register)
		if err != nil {
			t.Fatal(err)
		}
		service := out.References
		if service == nil {
			t.Fatal("missing reference service")
		}
		entry, ok := service.(*module).registry.Lookup("test-source")
		if !ok {
			t.Fatal("missing source")
		}
		return entry
	})
}

func TestBrokenSourceStopsRegistration(t *testing.T) {
	item := api.Contribution{Kind: "test-source", Entry: api.Entry{Lane: "test-lane", Source: api.Actions{}, Key: api.ScopedKey}}
	for _, sources := range [][]api.Contribution{{{}}, {item, item}} {
		h := registry.NewHost()
		out, err := registry.Register(h, "reference", Inputs{Sources: sources}, Register)
		if err == nil || out.References != nil {
			t.Fatal("published invalid sources")
		}
		if err := h.Start(t.Context()); err == nil {
			t.Fatal("started invalid source registry")
		}
	}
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
