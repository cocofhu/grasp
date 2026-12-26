package session

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/cocofhu/grasp/internal/plugintest"
	apperr "github.com/cocofhu/grasp/kernel/errors"
	"github.com/cocofhu/grasp/plugins/code-hosting/codehostingtest"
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
	search := plugins.Searcher()
	picked := []string{" " + repo.ID, " "}
	assertLaunchConversations(t, search, picked, id)
	assertLaunchGitHub(t, search, gh, picked)

	repos, err := conversation.References.SessionReferenceScope(id, "alice")
	if err != nil || len(repos.Repos) == 0 {
		t.Fatalf("session repositories: %v %+v", err, repos)
	}
	scope := chatref.ReferenceScope{UserID: "alice", AgentName: "agentA", Repos: repos.Repos}
	var selected []chatref.ReferenceInput
	for _, tc := range []struct{ part, kind, target string }{
		{"conversation", "conversation", id}, {"github", "github_pr", "acme/web#7"},
	} {
		input := chatref.ReferenceInput{Kind: tc.kind, Target: tc.target}
		if plugintest.Selected("reference/" + tc.part) {
			selected = append(selected, input)
			continue
		}
		_, err := prepareFixtureReferences(conversation, ctx, scope, []chatref.ReferenceInput{input})
		requireReferenceError(t, err, "reference_kind_invalid")
	}
	refs, err := prepareFixtureReferences(conversation, ctx, scope, selected)
	if err != nil || len(refs) != len(selected) {
		t.Fatalf("prepared: %+v %v", refs, err)
	}
	for i, ref := range refs {
		if ref.UserID != "alice" || ref.ID == "" || string(ref.Kind) != selected[i].Kind || ref.Target != selected[i].Target {
			t.Fatalf("prepared %v as %+v", selected[i], ref)
		}
	}

	if plugintest.Selected("reference/conversation") {
		_, err := prepareFixtureReferences(conversation, ctx, scope, []chatref.ReferenceInput{{Kind: "conversation", Target: "bob1"}})
		requireReferenceError(t, err, "reference_session_not_found")
	}
	if plugintest.Selected("reference/github") {
		var many []chatref.ReferenceInput
		for i := range 6 {
			many = append(many, chatref.ReferenceInput{Kind: "github_issue", Target: fmt.Sprintf("acme/web#%d", i+1)})
		}
		_, err := prepareFixtureReferences(conversation, ctx, scope, many)
		requireReferenceError(t, err, "reference_limit")
	}
}

func requireReferenceError(t *testing.T, err error, code apperr.Code) {
	t.Helper()
	var failure *ConversationError
	if !errors.As(err, &failure) || failure.Code != code {
		t.Fatalf("expected %s, got %v", code, err)
	}
}

// The conversation and GitHub lanes have the same names as their owning parts.
func checkReferenceLane(t *testing.T, lane string, result chatref.SearchResult, err error) bool {
	t.Helper()
	if !plugintest.Selected("reference/" + lane) {
		requireReferenceError(t, err, "reference_lane_invalid")
		if result.Items != nil {
			t.Fatalf("unselected %s returned candidates: %+v", lane, result.Items)
		}
		return false
	}
	if err != nil || result.Lane != lane || result.Error != nil {
		t.Fatalf("%s search: %+v %v", lane, result, err)
	}
	return true
}

func assertLaunchConversations(t *testing.T, search chatref.ReferenceSearcher, repos []string, id string) {
	t.Helper()
	res, err := search.SearchLaunchReferences(t.Context(), "alice", " agentA ", repos, chatref.ReferenceSearchQuery{Lane: "conversation"})
	if checkReferenceLane(t, "conversation", res, err) {
		items, ok := res.Items.([]chatref.ConversationCandidate)
		if !ok || len(items) != 1 || items[0].Target != id {
			t.Fatalf("own sessions only: %+v", res.Items)
		}
	}
}

func assertLaunchGitHub(t *testing.T, search chatref.ReferenceSearcher, gh *codehostingtest.GitHub, repos []string) {
	t.Helper()
	query := chatref.ReferenceSearchQuery{Lane: "github", Query: "bug"}
	res, err := search.SearchLaunchReferences(t.Context(), "alice", " agentA ", repos, query)
	if checkReferenceLane(t, "github", res, err) {
		if res.Source != "search" || len(gh.Queries) == 0 || !strings.HasPrefix(gh.Queries[len(gh.Queries)-1], "repo:acme/web ") {
			t.Fatalf("picked repo: %+v, queries: %v", res, gh.Queries)
		}
	} else if gh.Count("/search/issues") != 0 {
		t.Fatal("unselected GitHub source made a request")
	}
	res, err = search.SearchLaunchReferences(t.Context(), "alice", "agentA", nil, query)
	if checkReferenceLane(t, "github", res, err) && (res.Source != "none" || res.Hint != referenceHintNoRepo) {
		t.Fatalf("no repos picked: %+v", res)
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
