package session

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"

	refapi "github.com/cocofhu/grasp/internal/reference/api"

	"github.com/cocofhu/grasp/internal/conversationwire"
	"github.com/cocofhu/grasp/internal/plugintest"

	"github.com/cocofhu/grasp/internal/models"
)

func TestScopedReferencesSearchAndPrepare(t *testing.T) {
	plugintest.Requires(t, "reference")
	solo, db, gh, id := referenceFixture(t)
	ctx := context.Background()
	if err := db.Create(&models.SoloSession{ID: "bob1", UserID: "bob", Title: "bob 的", Status: models.SoloStatusClosed}).Error; err != nil {
		t.Fatal(err)
	}
	scope := ReferenceScope("alice", " agentA ", []models.SessionRepo{{RepoURL: "https://github.com/acme/web.git"}, {RepoURL: " "}})
	if scope.AgentName != "agentA" || len(scope.Repos) != 1 {
		t.Fatalf("scope: %+v", scope)
	}
	res, err := solo.SearchScopedReferences(ctx, scope, ReferenceSearchQuery{Lane: "solo"})
	items := res.Items.([]conversationwire.SoloCandidate)
	if err != nil || len(items) != 1 || items[0].Target != id {
		t.Fatalf("own sessions only: %+v %v", items, err)
	}
	res, err = solo.SearchScopedReferences(ctx, scope, ReferenceSearchQuery{Lane: "github", Query: "bug"})
	if err != nil || res.Error != nil || res.Source != "search" {
		t.Fatalf("github lane: %+v %v", res, err)
	}
	if q := gh.Queries[len(gh.Queries)-1]; !strings.HasPrefix(q, "repo:acme/web ") {
		t.Fatalf("scoped to selected repo: %q", q)
	}
	res, _ = solo.SearchScopedReferences(ctx, ReferenceScope("alice", "agentA", nil), ReferenceSearchQuery{Lane: "github", Query: "bug"})
	if res.Source != "none" || res.Hint == "" {
		t.Fatalf("no repos: %+v", res)
	}

	refs, err := prepareFixtureReferences(solo, ctx, scope, []ReferenceInput{{Kind: "solo", Target: id}, {Kind: "github_pr", Target: "acme/web#7"}})
	if err != nil || len(refs) != 2 || refs[0].UserID != "alice" || refs[1].UserID != "alice" || refs[0].ID == "" {
		t.Fatalf("prepared: %+v %v", refs, err)
	}
	var se *SoloError
	if _, err := prepareFixtureReferences(solo, ctx, scope, []ReferenceInput{{Kind: "solo", Target: "bob1"}}); !errors.As(err, &se) || se.Code != "reference_session_not_found" {
		t.Fatalf("foreign session: %v", err)
	}
	var many []ReferenceInput
	for i := 0; i < 6; i++ {
		many = append(many, ReferenceInput{Kind: "github_issue", Target: fmt.Sprintf("acme/web#%d", i+1)})
	}
	if _, err := prepareFixtureReferences(solo, ctx, scope, many); !errors.As(err, &se) || se.Code != "reference_limit" {
		t.Fatalf("limit: %v", err)
	}
}

func prepareFixtureReferences(s *SoloService, ctx context.Context, scope refapi.Scope, inputs []ReferenceInput) ([]models.MessageReference, error) {
	refs, err := s.references().Prepare(ctx, scope, inputs)
	if err != nil {
		return nil, err
	}
	for i := range refs {
		refs[i].UserID = scope.UserID
	}
	return refs, nil
}
