package artifact_test

import (
	"encoding/json"
	"fmt"
	"testing"

	"github.com/cocofhu/grasp/internal/databasetest"
	"github.com/cocofhu/grasp/plugins/artifact/artifacttest"
	toolregistry "github.com/cocofhu/grasp/plugins/mcp/api"
)

func TestArtifactMCPStoreListingContract(t *testing.T) {
	db := databasetest.TemporarySQLite(t)
	store := artifacttest.New(t, db, 0).API()
	const sessionID = "boundary-session"
	assertListing := func(expected string) {
		t.Helper()
		items, err := store.List(t.Context(), sessionID)
		if err != nil {
			t.Fatal(err)
		}
		got, err := json.Marshal(items)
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
		if _, err := store.Save(t.Context(), input.session, input.name, "json", input.body); err != nil {
			t.Fatal(err)
		}
	}
	record, found, err := store.GetRecord(t.Context(), sessionID, "notes.json")
	if err != nil || !found {
		t.Fatal("missing notes", err)
	}
	assertListing(fmt.Sprintf(`[{"local":true,"id":%q,"revision":2,"name":"notes.json","size":7,"sessionId":"boundary-session","kind":"json"}]`, record.ID))
	for _, name := range []string{"foreign.json"} {
		if _, found, err := store.LookupContent(t.Context(), sessionID, name); err != nil || found {
			t.Fatalf("Get returned %q outside the visible listing", name)
		}
	}
	if body, found, err := store.LookupContent(t.Context(), sessionID, "notes.json"); err != nil || !found || body != `{"n":2}` {
		t.Fatalf("Get = %q, %t", body, found)
	}
	assertArtifactLookup(t, store, sessionID, record.ID)
	if err := store.Delete(t.Context(), sessionID, "notes.json"); err != nil {
		t.Fatal(err)
	}
	assertListing(`[]`)
}

func assertArtifactLookup(t *testing.T, store toolregistry.ArtifactStore, sessionID, recordID string) {
	t.Helper()
	byName, err := store.DescribeFile(t.Context(), toolregistry.ArtifactRef{ID: recordID, Revision: 2})
	if err != nil {
		t.Fatal(err)
	}
	if byName.ID != recordID || byName.ID == "" || byName.Name != "notes.json" || byName.Revision != 2 {
		t.Fatalf("LookupArtifact returned %#v", byName)
	}
	owner, found, err := store.ArtifactSession(t.Context(), byName.ID)
	if err != nil || !found || owner != sessionID {
		t.Fatalf("ArtifactSession = %q, %t, %v", owner, found, err)
	}
	if owner, found, err := store.ArtifactSession(t.Context(), "absent"); err != nil || found || owner != "" {
		t.Fatalf("missing ArtifactSession = %q, %t, %v", owner, found, err)
	}
}
