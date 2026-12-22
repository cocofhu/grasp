package artifact_test

import (
	"encoding/json"
	"testing"

	artifactapi "github.com/cocofhu/grasp/internal/conversationwire/artifact/api"
	"github.com/cocofhu/grasp/internal/databasetest"
	"github.com/cocofhu/grasp/plugins/artifact"
	mcp "github.com/cocofhu/grasp/plugins/mcp/host"
)

func TestArtifactMCPStoreListingContract(t *testing.T) {
	db := databasetest.TemporarySQLite(t)
	store := mcp.NewArtifactStore(artifact.New(db, 0).API())
	const sessionID = "boundary-session"
	assertListing := func(expected string) {
		t.Helper()
		got, err := json.Marshal(store.List(sessionID))
		if err != nil || string(got) != expected {
			t.Fatalf("MCP listing = %s (%v), want %s", got, err, expected)
		}
	}
	assertListing(`[]`)
	for _, input := range []struct{ session, name, body string }{
		{sessionID, "notes.json", `{"n":1}`},
		{sessionID, "notes.json", `{"n":2}`},
		{"other-session", "foreign.json", `{}`},
	} {
		if _, err := store.Save(input.session, input.name, "json", input.body); err != nil {
			t.Fatal(err)
		}
	}
	assertListing(`[{"name":"notes.json","size":7}]`)
	for _, name := range []string{"foreign.json"} {
		if _, found := store.Get(sessionID, name); found {
			t.Fatalf("Get returned %q outside the visible listing", name)
		}
	}
	if body, found := store.Get(sessionID, "notes.json"); !found || body != `{"n":2}` {
		t.Fatalf("Get = %q, %t", body, found)
	}
	assertArtifactLookup(t, store, sessionID)
	deleter, ok := store.(mcp.ArtifactDeleter)
	if !ok {
		t.Fatal("MCP store lacks the deletion capability")
	}
	if err := deleter.Delete(sessionID, "notes.json"); err != nil {
		t.Fatal(err)
	}
	assertListing(`[]`)
}

func assertArtifactLookup(t *testing.T, store mcp.Store, sessionID string) {
	t.Helper()
	metadata, ok := store.(interface {
		LookupArtifact(string, string) (artifactapi.Artifact, bool)
		LookupArtifactByID(string) (artifactapi.Artifact, bool)
	})
	if !ok {
		t.Fatal("MCP store lacks Artifact metadata lookups")
	}
	byName, found := metadata.LookupArtifact(sessionID, "notes.json")
	if !found || byName.ID == "" || byName.Revision != 2 {
		t.Fatalf("LookupArtifact returned %#v, %t", byName, found)
	}
	byID, found := metadata.LookupArtifactByID(byName.ID)
	if !found || byID.Name != "notes.json" || byID.Revision != 2 || byID.ID != byName.ID {
		t.Fatalf("LookupArtifactByID returned %#v, %t", byID, found)
	}
}
