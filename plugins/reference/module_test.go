package reference

import (
	"slices"
	"testing"

	"github.com/cocofhu/grasp/internal/conversationwire"
	"github.com/cocofhu/grasp/internal/reference/api"
	"github.com/cocofhu/grasp/plugins/reference/testdata/referencetest"
)

func TestRegisteredSourcesRunContract(t *testing.T) {
	want := []conversationwire.ReferenceKind{
		conversationwire.ConversationReference,
		conversationwire.IssueReference,
		conversationwire.PullReference,
		conversationwire.DiscussionReference,
		conversationwire.ArtifactReference,
	}
	if got := newModule(sourceActions{}).registry.Kinds(); !slices.Equal(got, want) {
		t.Fatalf("source kinds in registration order = %v, want %v", got, want)
	}
	for _, kind := range want {
		t.Run(string(kind), func(t *testing.T) {
			referencetest.RunContractTests(t, func(actions api.Actions) api.Entry {
				m := newModule(sourceActions{Conversation: actions, Issue: actions, Pull: actions, Discussion: actions, Artifact: actions})
				entry, ok := m.registry.Lookup(kind)
				if !ok {
					t.Fatalf("%s is absent from the registry", kind)
				}
				return entry
			})
		})
	}
}
