package api

import (
	"context"
	"strings"
	"testing"

	"github.com/cocofhu/grasp/internal/conversationwire"
	"github.com/cocofhu/grasp/internal/plugin"
)

func TestMergeBindingsCombinesOwners(t *testing.T) {
	search := func(context.Context, Scope, SearchQuery) (SearchResult, error) { return SearchResult{}, nil }
	read := func(context.Context, ReadRequest) (HistoryPage, error) { return HistoryPage{}, nil }
	merged, err := MergeBindings(
		Bindings{Solo: Actions{SearchPage: search}, Discussion: Actions{SearchPage: search}},
		Bindings{Solo: Actions{ReadPage: read}, Issue: Actions{ReadPage: read}},
	)
	if err != nil {
		t.Fatal(err)
	}
	if merged.Solo.SearchPage == nil || merged.Solo.ReadPage == nil || merged.Discussion.SearchPage == nil ||
		merged.Issue.ReadPage == nil || merged.Pull.ReadPage != nil {
		t.Fatalf("merged bindings lost or invented operations: %+v", merged)
	}

	_, err = MergeBindings(Bindings{Pull: Actions{ReadPage: read}}, Bindings{Pull: Actions{ReadPage: read}})
	if err == nil || !strings.Contains(err.Error(), "reference github_pr: read is supplied twice") {
		t.Fatalf("duplicate operation error = %v", err)
	}
}

func TestBindUsesTheProvidedImplementation(t *testing.T) {
	var got Bindings
	host, err := plugin.Load(provider{func(b Bindings) Module { got = b; return unavailable{} }})
	if err != nil {
		t.Fatal(err)
	}
	pin := func(_ context.Context, _ Scope, ref conversationwire.Reference) conversationwire.Reference {
		return ref
	}
	Bind(host, Bindings{Solo: Actions{PinReference: pin}})
	if got.Solo.PinReference == nil {
		t.Fatal("Bind did not pass the bindings to the provided factory")
	}
}

type provider struct{ build Factory }

func (provider) Name() string { return "reference" }

func (p provider) Register(h *plugin.Host) error { return Implementation.Provide(h, p.build) }
