package mcp_test

import (
	"encoding/json"
	"testing"

	"github.com/cocofhu/grasp/internal/artifact"
	artifactapi "github.com/cocofhu/grasp/internal/artifact/api"
	"github.com/cocofhu/grasp/internal/databasetest"
	"github.com/cocofhu/grasp/internal/mcp"
)

func TestArtifactMCPStoreListingContract(t *testing.T) {
	db := databasetest.TemporarySQLite(t)
	store := mcp.NewArtifactStore(artifact.New(db, 0).API())
	const runID = "boundary-run"
	assertListing := func(expected string) {
		t.Helper()
		got, err := json.Marshal(store.List(runID))
		if err != nil || string(got) != expected {
			t.Fatalf("MCP listing = %s (%v), want %s", got, err, expected)
		}
	}
	assertListing(`[]`)
	for _, input := range []struct{ run, name, body string }{
		{runID, "notes.json", `{"n":1}`},
		{runID, "notes.json", `{"n":2}`},
		{runID, "feedback_index.json", `{"old":true}`},
		{runID, "feedback.review.r1.json", `{"old":true}`},
		{"other-run", "foreign.json", `{}`},
	} {
		if _, err := store.Save(input.run, "n1", input.name, "json", input.body); err != nil {
			t.Fatal(err)
		}
	}
	assertListing(`[{"name":"notes.json","node":"n1","size":7}]`)
	for _, name := range []string{"feedback_index.json", "feedback.review.r1.json", "foreign.json"} {
		if _, found := store.Get(runID, name); found {
			t.Fatalf("Get returned %q outside the visible listing", name)
		}
	}
	if body, found := store.Get(runID, "notes.json"); !found || body != `{"n":2}` {
		t.Fatalf("Get = %q, %t", body, found)
	}
	assertArtifactLookup(t, store, runID)
	stamps, ok := store.(mcp.StampStore)
	if !ok {
		t.Fatal("MCP store lacks the revision capability")
	}
	views := stamps.Stamps(runID)
	if len(views) != 1 || views[0] != (mcp.ArtifactStamp{Name: "notes.json", Node: "n1", Revision: 2}) {
		t.Fatalf("Stamps = %#v", views)
	}
	deleter, ok := store.(mcp.ArtifactDeleter)
	if !ok {
		t.Fatal("MCP store lacks the deletion capability")
	}
	if err := deleter.Delete(runID, "notes.json"); err != nil {
		t.Fatal(err)
	}
	assertListing(`[]`)
}

func assertArtifactLookup(t *testing.T, store mcp.Store, runID string) {
	t.Helper()
	metadata, ok := store.(interface {
		LookupArtifact(string, string) (artifactapi.Artifact, bool)
		LookupArtifactByID(string) (artifactapi.Artifact, bool)
	})
	if !ok {
		t.Fatal("MCP store lacks Artifact metadata lookups")
	}
	byName, found := metadata.LookupArtifact(runID, "notes.json")
	if !found || byName.ID == "" || byName.Revision != 2 {
		t.Fatalf("LookupArtifact returned %#v, %t", byName, found)
	}
	byID, found := metadata.LookupArtifactByID(byName.ID)
	if !found || byID.Name != "notes.json" || byID.Revision != 2 || byID.ID != byName.ID {
		t.Fatalf("LookupArtifactByID returned %#v, %t", byID, found)
	}
}

func TestMCPStructuredNamesUseReservedKind(t *testing.T) {
	for _, name := range []string{
		mcp.PlanArtifactName, mcp.ClarifiedRequirementArtifactName, mcp.ResearchArtifactName,
		mcp.RootCauseArtifactName, mcp.TestResultArtifactName, mcp.ReviewArtifactName,
		mcp.ImplementationResultArtifactName, mcp.MergeRequestArtifactName, mcp.PreflightArtifactName,
		mcp.NodeOutcomeArtifactName,
	} {
		if kind, reserved := mcp.ExpectedKindForReservedName(name); !reserved || kind != "json" {
			t.Errorf("reserved kind for %q = %q, %t", name, kind, reserved)
		}
	}
}
