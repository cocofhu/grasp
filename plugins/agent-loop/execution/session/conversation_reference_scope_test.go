package session

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/cocofhu/grasp/internal/plugintest"
	apperr "github.com/cocofhu/grasp/kernel/errors"
	conversationopsapi "github.com/cocofhu/grasp/plugins/agent-loop/execution/api"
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

func TestProjectMentionsBeforeAndAfterFirstMessage(t *testing.T) {
	plugintest.Requires(t, "reference/conversation")
	s, db, _, id, plugins := referenceFixture(t)
	ctx := t.Context()
	old, err := s.Require(id, "alice")
	if err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&conversationschema.Conversation{ID: "outside", UserID: "alice", ProjectID: "other", Status: sessionstate.Closed}).Error; err != nil {
		t.Fatal(err)
	}
	seedConversationMessages(t, db, id, time.Now(), conversationschema.ConversationMessage{ID: "anchor", Role: "user", Content: "Keep the design"})
	q := chatref.ReferenceSearchQuery{Lane: chatref.SearchLaneConversation, ProjectID: old.ProjectID}
	launch := func(actor string) (chatref.SearchResult, error) {
		return plugins.Searcher().SearchLaunchReferences(ctx, actor, "agentA", nil, q)
	}
	personal, err := plugins.Searcher().SearchLaunchReferences(ctx, "alice", "agentA", nil, chatref.ReferenceSearchQuery{Lane: chatref.SearchLaneConversation})
	if err != nil || len(personal.Items.([]chatref.ConversationCandidate)) != 2 {
		t.Fatalf("personal search: %+v %v", personal, err)
	}
	row := grantSharedChat(t, s, old)
	if _, err := launch("other"); err == nil {
		t.Fatal("non-member searched a shared project")
	}
	for _, actor := range []string{"alice", "bob"} {
		res, err := launch(actor)
		if err != nil {
			t.Fatal(err)
		}
		items := res.Items.([]chatref.ConversationCandidate)
		if len(items) != 2 ||
			!slices.ContainsFunc(items, func(c chatref.ConversationCandidate) bool { return c.Target == id }) ||
			!slices.ContainsFunc(items, func(c chatref.ConversationCandidate) bool { return c.Target == row.ID }) {
			t.Fatalf("%s launch candidates: %+v", actor, items)
		}
		draft := q
		draft.Targets = []string{id, "outside", "missing"}
		res, err = plugins.Searcher().SearchLaunchReferences(ctx, actor, "agentA", nil, draft)
		if err != nil {
			t.Fatal(err)
		}
		if selected := res.Items.([]chatref.ConversationCandidate); len(selected) != 1 || selected[0].Target != id {
			t.Fatalf("%s selected project chats: %+v", actor, selected)
		}
		res, err = plugins.Searcher().SearchReferences(ctx, row.ID, actor, chatref.ReferenceSearchQuery{Lane: chatref.SearchLaneConversation, ProjectID: "other"})
		if err != nil {
			t.Fatal(err)
		}
		items = res.Items.([]chatref.ConversationCandidate)
		if len(items) != 1 || items[0].Target != id {
			t.Fatalf("%s saved chat candidates: %+v", actor, items)
		}
	}
	gate := newGateChat(true)
	defer gate.release()
	s.SetChatterForTest(projectReplyChat{gate})
	send := func(target string) error {
		_, err := s.QueueTurn(row.ID, "bob", conversationopsapi.TurnInput{
			ClientMessageID: uuid.NewString(), Text: "use this",
			References: []chatref.ReferenceInput{{Kind: "conversation", Target: target}},
		})
		return err
	}
	requireReferenceError(t, send("outside"), "reference_session_not_found")
	requireReferenceError(t, send(row.ID), "self_reference")
	if err := send(id); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "member first message", gate.started)
	page, err := s.MessagePage(row.ID, "bob", "", 30)
	msgs := page.Messages
	if err != nil || len(msgs) == 0 || len(msgs[0].References) != 1 {
		t.Fatalf("saved first message: %v %+v", err, msgs)
	}
	ref := msgs[0].References[0]
	if ref.Target != id || ref.Anchor != "anchor" || ref.Error != "" {
		t.Fatalf("pinned reference: %+v", ref)
	}
	gate.mu.Lock()
	prompt := gate.prompts[0]
	gate.mu.Unlock()
	if !strings.Contains(prompt, "Keep the design") || !strings.Contains(prompt, `read_reference(ref="`+ref.ID) {
		t.Fatalf("missing pinned history in prompt: %q", prompt)
	}
	grantProjectChat(t, s, old.ProjectID, false)
	owner, err := launch("alice")
	if err != nil || len(owner.Items.([]chatref.ConversationCandidate)) != 2 {
		t.Fatalf("owner's shared side chat lost its project scope: %+v %v", owner, err)
	}
	if _, err := launch("bob"); err == nil {
		t.Fatal("revoked member searched the project")
	}
	if _, err := plugins.Searcher().SearchReferences(ctx, row.ID, "bob", q); err == nil {
		t.Fatal("revoked member searched the chat")
	}
}
