package reference

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"testing"

	apperr "github.com/cocofhu/grasp/kernel/errors"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/chatref"
	"github.com/cocofhu/grasp/plugins/reference/api"
	referencecodes "github.com/cocofhu/grasp/plugins/reference/api/errcodes"
)

func TestPrepareKeepsFirstReferenceAcrossGitHubSources(t *testing.T) {
	ctx := t.Context()
	scope := chatref.ReferenceScope{SessionID: "current", UserID: "owner"}
	var calls []chatref.ReferenceInput
	bind := func(kind chatref.ReferenceKind) api.Actions {
		return api.Actions{PrepareReference: func(got context.Context, s chatref.ReferenceScope, in chatref.ReferenceInput) (chatref.Reference, error) {
			if got != ctx || s.SessionID != scope.SessionID || s.UserID != scope.UserID {
				t.Fatalf("prepare scope changed: %+v", s)
			}
			calls = append(calls, in)
			return chatref.Reference{Kind: kind, Target: in.Target, Anchor: strconv.Itoa(in.Revision)}, nil
		}}
	}
	m := &module{}
	for _, kind := range []chatref.ReferenceKind{chatref.ReferenceKindGitHubIssue, chatref.ReferenceKindGitHubPR} {
		if err := m.registry.Register(kind, api.Entry{Lane: chatref.SearchLaneGitHub, Source: bind(kind), Key: api.GitHubKey}); err != nil {
			t.Fatal(err)
		}
	}
	if err := m.registry.Register(chatref.ReferenceKindArtifact, api.Entry{Lane: chatref.SearchLaneArtifact, Source: bind(chatref.ReferenceKindArtifact), Key: api.ScopedKey}); err != nil {
		t.Fatal(err)
	}
	refs, err := m.Prepare(ctx, scope, []chatref.ReferenceInput{
		{Kind: " " + string(chatref.ReferenceKindGitHubIssue) + " ", Target: " Org/Repo#1 "},
		{Kind: string(chatref.ReferenceKindGitHubPR), Target: "org/repo#1"},
		{Kind: string(chatref.ReferenceKindArtifact), Target: "item", Revision: 2},
	})
	if err != nil || len(refs) != 2 || len(calls) != 3 {
		t.Fatalf("prepare returned %d references, made %d calls, error %v", len(refs), len(calls), err)
	}
	if calls[0].Kind != string(chatref.ReferenceKindGitHubIssue) || calls[0].Target != "Org/Repo#1" {
		t.Fatalf("prepare passed untrimmed input: %+v", calls[0])
	}
	if refs[0].Kind != chatref.ReferenceKindGitHubIssue || refs[0].Target != "Org/Repo#1" || refs[1].Kind != chatref.ReferenceKindArtifact || refs[1].Anchor != "2" {
		t.Fatalf("prepare changed reference order or metadata: %+v", refs)
	}
	for _, ref := range refs {
		if !strings.HasPrefix(ref.ID, "ref-") || len(ref.ID) != 12 || ref.CreatedAt.IsZero() {
			t.Fatalf("prepare changed assigned reference metadata: %+v", ref)
		}
	}
	_, err = m.Prepare(ctx, scope, []chatref.ReferenceInput{{Kind: "unsupported"}})
	var coded *apperr.Error
	if !errors.As(err, &coded) || coded.Status != http.StatusBadRequest || coded.Code != referencecodes.ReferenceKindInvalid {
		t.Fatalf("unsupported reference returned %v", err)
	}
}
