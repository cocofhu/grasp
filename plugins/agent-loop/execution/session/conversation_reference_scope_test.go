package session

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/cocofhu/grasp/plugins/agent-loop/execution/references"
	"github.com/cocofhu/grasp/internal/conversationwire"
	"github.com/cocofhu/grasp/internal/models"
	"github.com/cocofhu/grasp/internal/plugintest"
	conversationschema "github.com/cocofhu/grasp/plugins/conversation/records/schema"

	"github.com/cocofhu/grasp/plugins/projects/repositories/api/reporef"
)

func TestScopedReferencesSearchAndPrepare(t *testing.T) {
	plugintest.Requires(t, "reference")
	conversation, db, gh, id := referenceFixture(t)
	ctx := context.Background()
	if err := db.Create(&conversationschema.Conversation{ID: "bob1", UserID: "bob", Title: "bob 的", Status: models.ConversationStatusClosed}).Error; err != nil {
		t.Fatal(err)
	}
	scope := references.Scope("alice", " agentA ", []reporef.SessionRepo{{RepoURL: "https://github.com/acme/web.git"}, {RepoURL: " "}})
	if scope.AgentName != "agentA" || len(scope.Repos) != 1 {
		t.Fatalf("scope: %+v", scope)
	}
	res, err := conversation.References.SearchScopedReferences(ctx, scope, conversationwire.ReferenceSearchQuery{Lane: "conversation"})
	items := res.Items.([]conversationwire.ConversationCandidate)
	if err != nil || len(items) != 1 || items[0].Target != id {
		t.Fatalf("own sessions only: %+v %v", items, err)
	}
	res, err = conversation.References.SearchScopedReferences(ctx, scope, conversationwire.ReferenceSearchQuery{Lane: "github", Query: "bug"})
	if err != nil || res.Error != nil || res.Source != "search" {
		t.Fatalf("github lane: %+v %v", res, err)
	}
	if q := gh.Queries[len(gh.Queries)-1]; !strings.HasPrefix(q, "repo:acme/web ") {
		t.Fatalf("scoped to selected repo: %q", q)
	}
	res, _ = conversation.References.SearchScopedReferences(ctx, references.Scope("alice", "agentA", nil), conversationwire.ReferenceSearchQuery{Lane: "github", Query: "bug"})
	if res.Source != "none" || res.Hint == "" {
		t.Fatalf("no repos: %+v", res)
	}

	refs, err := prepareFixtureReferences(conversation, ctx, scope, []conversationwire.ReferenceInput{{Kind: "conversation", Target: id}, {Kind: "github_pr", Target: "acme/web#7"}})
	if err != nil || len(refs) != 2 || refs[0].UserID != "alice" || refs[1].UserID != "alice" || refs[0].ID == "" {
		t.Fatalf("prepared: %+v %v", refs, err)
	}
	var se *ConversationError
	if _, err := prepareFixtureReferences(conversation, ctx, scope, []conversationwire.ReferenceInput{{Kind: "conversation", Target: "bob1"}}); !errors.As(err, &se) || se.Code != "reference_session_not_found" {
		t.Fatalf("foreign session: %v", err)
	}
	var many []conversationwire.ReferenceInput
	for i := range 6 {
		many = append(many, conversationwire.ReferenceInput{Kind: "github_issue", Target: fmt.Sprintf("acme/web#%d", i+1)})
	}
	if _, err := prepareFixtureReferences(conversation, ctx, scope, many); !errors.As(err, &se) || se.Code != "reference_limit" {
		t.Fatalf("limit: %v", err)
	}
}

func prepareFixtureReferences(s *Service, ctx context.Context, scope conversationwire.ReferenceScope, inputs []conversationwire.ReferenceInput) ([]models.MessageReference, error) {
	refs, err := s.References.PrepareScoped(ctx, scope, inputs)
	if err != nil {
		return nil, err
	}
	for i := range refs {
		refs[i].UserID = scope.UserID
	}
	return refs, nil
}
