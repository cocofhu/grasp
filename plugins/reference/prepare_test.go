package reference

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"testing"

	"github.com/cocofhu/grasp/internal/apperr"
	"github.com/cocofhu/grasp/internal/conversationwire"
	"github.com/cocofhu/grasp/plugins/reference/api"
)

func TestPrepareKeepsFirstReferenceAcrossGitHubSources(t *testing.T) {
	ctx := t.Context()
	scope := conversationwire.ReferenceScope{SessionID: "current", UserID: "owner"}
	var calls []conversationwire.ReferenceInput
	bind := func(kind conversationwire.ReferenceKind) api.Actions {
		return api.Actions{PrepareReference: func(got context.Context, s conversationwire.ReferenceScope, in conversationwire.ReferenceInput) (conversationwire.Reference, error) {
			if got != ctx || s.SessionID != scope.SessionID || s.UserID != scope.UserID {
				t.Fatalf("prepare scope changed: %+v", s)
			}
			calls = append(calls, in)
			return conversationwire.Reference{Kind: kind, Target: in.Target, Anchor: strconv.Itoa(in.Revision)}, nil
		}}
	}
	m := &module{}
	for _, kind := range []conversationwire.ReferenceKind{conversationwire.IssueReference, conversationwire.PullReference} {
		if err := m.registry.Register(kind, api.Entry{Lane: conversationwire.GitHubLane, Source: bind(kind), Key: api.GitHubKey}); err != nil {
			t.Fatal(err)
		}
	}
	if err := m.registry.Register(conversationwire.ArtifactReference, api.Entry{Lane: conversationwire.ArtifactLane, Source: bind(conversationwire.ArtifactReference), Key: api.ScopedKey}); err != nil {
		t.Fatal(err)
	}
	refs, err := m.Prepare(ctx, scope, []conversationwire.ReferenceInput{
		{Kind: " " + string(conversationwire.IssueReference) + " ", Target: " Org/Repo#1 "},
		{Kind: string(conversationwire.PullReference), Target: "org/repo#1"},
		{Kind: string(conversationwire.ArtifactReference), Target: "item", Revision: 2},
	})
	if err != nil || len(refs) != 2 || len(calls) != 3 {
		t.Fatalf("prepare returned %d references, made %d calls, error %v", len(refs), len(calls), err)
	}
	if calls[0].Kind != string(conversationwire.IssueReference) || calls[0].Target != "Org/Repo#1" {
		t.Fatalf("prepare passed untrimmed input: %+v", calls[0])
	}
	if refs[0].Kind != conversationwire.IssueReference || refs[0].Target != "Org/Repo#1" || refs[1].Kind != conversationwire.ArtifactReference || refs[1].Anchor != "2" {
		t.Fatalf("prepare changed reference order or metadata: %+v", refs)
	}
	for _, ref := range refs {
		if !strings.HasPrefix(ref.ID, "ref-") || len(ref.ID) != 12 || ref.CreatedAt.IsZero() {
			t.Fatalf("prepare changed assigned reference metadata: %+v", ref)
		}
	}
	_, err = m.Prepare(ctx, scope, []conversationwire.ReferenceInput{{Kind: "unsupported"}})
	var coded *apperr.Error
	if !errors.As(err, &coded) || coded.Status != http.StatusBadRequest || coded.Code != apperr.ReferenceKindInvalid {
		t.Fatalf("unsupported reference returned %v", err)
	}
}
