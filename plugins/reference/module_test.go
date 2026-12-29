package reference

import (
	"context"
	"errors"
	"testing"

	"github.com/cocofhu/grasp/kernel/i18n"
	"github.com/cocofhu/grasp/kernel/registry"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/chatref"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/message"
	"github.com/cocofhu/grasp/plugins/projects/repositories/api/reporef"
	"github.com/cocofhu/grasp/plugins/reference/api"
	"github.com/cocofhu/grasp/plugins/reference/testdata/referencetest"
)

type projectFixture struct{ denied error }

func missingSource(context.Context, i18n.Tag, string, string) (chatref.Reference, error) {
	return chatref.Reference{Kind: "removed", UserID: "user", Target: "item", Anchor: "3"}, nil
}

func (p projectFixture) ReferenceScopes() chatref.ReferenceScopes { return p }
func (p projectFixture) LaunchConversationScope(_ context.Context, user, projectID string) (chatref.ReferenceScope, error) {
	return chatref.ReferenceScope{UserID: user, SharedProjectID: projectID}, p.denied
}
func (p projectFixture) SessionReferenceScope(id, user string) (chatref.ReferenceScope, error) {
	return chatref.ReferenceScope{SessionID: id, UserID: user}, p.denied
}
func (p projectFixture) Snapshot(_ []reporef.RepoChoice) ([]reporef.SessionRepo, error) {
	return nil, p.denied
}

func TestReferenceSearchUsesProjectScopesBeforeSource(t *testing.T) {
	var calls []chatref.ReferenceScope
	actions := api.Actions{SearchPage: func(_ context.Context, scope chatref.ReferenceScope, _ chatref.ReferenceSearchQuery) (chatref.SearchResult, error) {
		calls = append(calls, scope)
		return chatref.SearchResult{}, nil
	}}
	source := api.Contribution{Kind: "test-source", Entry: api.Entry{Lane: "test-lane", Source: actions, Key: api.ScopedKey}}
	q := chatref.ReferenceSearchQuery{Lane: source.Entry.Lane}
	denied := errors.New("scope unavailable")
	for _, expected := range []error{denied, nil} {
		out, err := Register(registry.Env{}, Inputs{LookupAttached: missingSource, Repositories: projectFixture{denied: expected}, Project: projectFixture{denied: expected}, Sources: []api.Contribution{source}})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := out.Search.SearchReferences(t.Context(), "session", "owner", q); !errors.Is(err, expected) {
			t.Fatalf("session scope: got %v, want %v", err, expected)
		}
		if _, err := out.Search.SearchLaunchReferences(t.Context(), "owner", " agent ", []string{" "}, q); !errors.Is(err, expected) {
			t.Fatalf("launch scope: got %v, want %v", err, expected)
		}
		if expected != nil && len(calls) != 0 {
			t.Fatal("denied search reached a source")
		}
	}
	if len(calls) != 2 || calls[0].SessionID != "session" || calls[0].UserID != "owner" || calls[1].AgentName != "agent" || calls[1].UserID != "owner" {
		t.Fatalf("search scopes = %+v", calls)
	}
}

func TestReferenceRequiresProject(t *testing.T) {
	if _, err := Register(registry.Env{}, Inputs{}); err == nil {
		t.Fatal("registered references without a project")
	}
}

func TestSourceContributedThroughConstructor(t *testing.T) {
	referencetest.RunContractTests(t, func(actions api.Actions) api.Entry {
		in := Inputs{LookupAttached: missingSource, Repositories: projectFixture{}, Project: projectFixture{}, Sources: []api.Contribution{{Kind: "test-source", Entry: api.Entry{Lane: "test-lane", Source: actions, Key: api.ScopedKey}}}}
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
		out, err := registry.Register(h, "reference", Inputs{LookupAttached: missingSource, Repositories: projectFixture{}, Project: projectFixture{}, Sources: sources}, Register)
		if err == nil || out.References != nil {
			t.Fatal("published invalid sources")
		}
		if err := h.Start(t.Context()); err == nil {
			t.Fatal("started invalid source registry")
		}
	}
}

func TestUnknownSourceCannotFallBackToAnotherProvider(t *testing.T) {
	m := &module{lookup: missingSource}
	actions := api.Actions{PrepareReference: func(context.Context, chatref.ReferenceScope, chatref.ReferenceInput) (chatref.Reference, error) {
		return chatref.Reference{Kind: "removed", Target: "item"}, nil
	}}
	if err := m.registry.Register("selected", api.Entry{Lane: "selected", Source: actions, Key: api.ScopedKey}); err != nil {
		t.Fatal(err)
	}
	if refs, err := m.Prepare(t.Context(), chatref.ReferenceScope{}, []chatref.ReferenceInput{{Kind: "selected", Target: "item"}}); err == nil || len(refs) != 0 {
		t.Fatalf("resolved an unselected kind: %+v, %v", refs, err)
	}
	if _, err := m.ReadAttached(t.Context(), "current", "ref", message.ConversationHistoryRequest{}); err == nil {
		t.Fatal("accepted unknown source")
	}
	if _, err := m.AttachedFile(t.Context(), "current", "ref"); err == nil {
		t.Fatal("downloaded unknown source")
	}
	if d := m.Describe(t.Context(), chatref.ReferenceDisplayRequest{}); d.Text != "" || d.GitHubGuide {
		t.Fatal(d)
	}
}
