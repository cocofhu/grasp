package reference

import (
	"testing"

	"github.com/cocofhu/grasp/kernel/registry"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/chatref"
	"github.com/cocofhu/grasp/plugins/reference/api"
	"github.com/cocofhu/grasp/plugins/reference/testdata/referencetest"
)

type projectFixture struct{}
type scopeFixture struct{ chatref.ReferenceScopes }

func (projectFixture) ReferenceScopes() chatref.ReferenceScopes { return scopeFixture{} }

func TestReferenceRequiresProject(t *testing.T) {
	if _, err := Register(registry.Env{}, Inputs{}); err == nil {
		t.Fatal("registered references without a project")
	}
}

func TestSourceContributedThroughConstructor(t *testing.T) {
	referencetest.RunContractTests(t, func(actions api.Actions) api.Entry {
		in := Inputs{Project: projectFixture{}, Sources: []api.Contribution{{Kind: "test-source", Entry: api.Entry{Lane: "test-lane", Source: actions, Key: api.ScopedKey}}}}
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
		out, err := registry.Register(h, "reference", Inputs{Project: projectFixture{}, Sources: sources}, Register)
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
	if _, err := m.Read(t.Context(), chatref.ReferenceReadRequest{}); err == nil {
		t.Fatal("accepted unknown source")
	}
	if d := m.Describe(t.Context(), chatref.ReferenceDisplayRequest{}); d.Text != "" || d.GitHubGuide {
		t.Fatal(d)
	}
}
