package session

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/cocofhu/grasp/internal/plugintest"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/chatref"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/sessionstate"
	conversationschema "github.com/cocofhu/grasp/plugins/conversation/records/schema"
	"github.com/cocofhu/grasp/plugins/projects/repositories/repositorytest"
)

func TestScopedReferencesSearchAndPrepare(t *testing.T) {
	plugintest.Requires(t, "reference")
	conversation, db, gh, id, plugins := referenceFixture(t)
	ctx := context.Background()
	if err := db.Create(&conversationschema.Conversation{ID: "bob1", UserID: "bob", Title: "bob 的", Status: sessionstate.Closed}).Error; err != nil {
		t.Fatal(err)
	}
	var repo repositorytest.Row
	if err := repositorytest.First(db.Where("name = ?", "web"), &repo); err != nil {
		t.Fatal(err)
	}
	res, err := plugins.Searcher().SearchLaunchReferences(ctx, "alice", " agentA ", []string{" " + repo.ID, " "}, chatref.ReferenceSearchQuery{Lane: "conversation"})
	items := res.Items.([]chatref.ConversationCandidate)
	if err != nil || len(items) != 1 || items[0].Target != id {
		t.Fatalf("own sessions only: %+v %v", items, err)
	}
	res, err = plugins.Searcher().SearchLaunchReferences(ctx, "alice", " agentA ", []string{" " + repo.ID, " "}, chatref.ReferenceSearchQuery{Lane: "github", Query: "bug"})
	if err != nil || res.Error != nil || res.Source != "search" {
		t.Fatalf("github lane: %+v %v", res, err)
	}
	if q := gh.Queries[len(gh.Queries)-1]; !strings.HasPrefix(q, "repo:acme/web ") {
		t.Fatalf("scoped to selected repo: %q", q)
	}
	res, _ = plugins.References.Search(ctx, chatref.ReferenceScope{UserID: "alice", AgentName: "agentA"}, chatref.ReferenceSearchQuery{Lane: "github", Query: "bug"})
	if res.Source != "none" || res.Hint == "" {
		t.Fatalf("no repos: %+v", res)
	}

	repos, err := conversation.References.SessionReferenceScope(id, "alice")
	if err != nil || len(repos.Repos) == 0 {
		t.Fatalf("session repositories: %v %+v", err, repos)
	}
	scope := chatref.ReferenceScope{UserID: "alice", AgentName: "agentA", Repos: repos.Repos}
	refs, err := prepareFixtureReferences(conversation, ctx, scope, []chatref.ReferenceInput{{Kind: "conversation", Target: id}, {Kind: "github_pr", Target: "acme/web#7"}})
	if err != nil || len(refs) != 2 || refs[0].UserID != "alice" || refs[1].UserID != "alice" || refs[0].ID == "" {
		t.Fatalf("prepared: %+v %v", refs, err)
	}
	var se *ConversationError
	if _, err := prepareFixtureReferences(conversation, ctx, scope, []chatref.ReferenceInput{{Kind: "conversation", Target: "bob1"}}); !errors.As(err, &se) || se.Code != "reference_session_not_found" {
		t.Fatalf("foreign session: %v", err)
	}
	var many []chatref.ReferenceInput
	for i := range 6 {
		many = append(many, chatref.ReferenceInput{Kind: "github_issue", Target: fmt.Sprintf("acme/web#%d", i+1)})
	}
	if _, err := prepareFixtureReferences(conversation, ctx, scope, many); !errors.As(err, &se) || se.Code != "reference_limit" {
		t.Fatalf("limit: %v", err)
	}
}

func prepareFixtureReferences(s *Service, ctx context.Context, scope chatref.ReferenceScope, inputs []chatref.ReferenceInput) ([]chatref.Reference, error) {
	refs, err := s.References.PrepareScoped(ctx, scope, inputs)
	if err != nil {
		return nil, err
	}
	for i := range refs {
		refs[i].UserID = scope.UserID
	}
	return refs, nil
}
