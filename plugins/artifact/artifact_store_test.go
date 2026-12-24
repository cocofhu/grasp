package artifact_test

import (
	"errors"
	"testing"

	"github.com/cocofhu/grasp/internal/databasetest"
	"github.com/cocofhu/grasp/plugins/artifact/artifacttest"
	artifactschema "github.com/cocofhu/grasp/plugins/artifact/schema"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/attachments"
	conversationschema "github.com/cocofhu/grasp/plugins/conversation/records/schema"
)

func TestArtifactService(t *testing.T) {
	db := databasetest.TemporarySQLite(t)
	db.Create(&conversationschema.Conversation{ID: "r1", UserID: "alice"})
	s := artifacttest.New(t, db, 0).Store

	id, err := s.Save("r1", "doc", "markdown", "hello")
	if err != nil || id == "" {
		t.Fatalf("save: %v id=%s", err, id)
	}
	// Idempotent replace by name.
	id2, err := s.Save("r1", "doc", "markdown", "updated")
	if err != nil || id2 != id {
		t.Fatalf("replace should keep id: %s vs %s", id2, id)
	}
	content, ok, err := s.LookupContent(t.Context(), "r1", "doc")
	if err != nil {
		t.Fatal(err)
	}
	if !ok || content != "updated" {
		t.Fatalf("get: %q %v", content, ok)
	}
	if _, ok, err := s.LookupContent(t.Context(), "r1", "missing"); err != nil || ok {
		t.Fatal("missing artifact")
	}

	if _, err := s.Save("r1", "second", "text", "x"); err != nil {
		t.Fatal(err)
	}
	if items, err := s.List(t.Context(), "r1"); err != nil || len(items) != 2 {
		t.Fatal("list scoped to session")
	}
	bySession, err := s.BySession(t.Context(), "r1")
	if err != nil || len(bySession) != 2 {
		t.Fatal("by session")
	}
	requireArtifactMetadata(t, "BySession", bySession)
	all, total, pageErr := s.AllPage(t.Context(), attachments.Filter{UserID: "alice"}, 1, 10)
	if pageErr != nil {
		t.Fatal(pageErr)
	}
	if total != 2 || len(all) != 2 {
		t.Fatal("all")
	}
	requireArtifactMetadata(t, "AllPage", all)
	rec, ok, err := s.GetByID(t.Context(), id)
	if err != nil {
		t.Fatal(err)
	}
	if !ok || rec.SessionID != "r1" {
		t.Fatalf("getbyid: %+v %v", rec, ok)
	}
	if rec.Content != "updated" {
		t.Fatalf("GetByID should include Content, got %q", rec.Content)
	}
	if _, ok, err := s.GetByID(t.Context(), "ghost"); err != nil || ok {
		t.Fatal("missing id")
	}
}

func requireArtifactMetadata(t *testing.T, method string, rows []artifactschema.Artifact) {
	t.Helper()
	for _, a := range rows {
		if a.Content != "" {
			t.Fatalf("%s should omit Content, got %q for %s", method, a.Content, a.Name)
		}
		if a.Name == "" || a.SizeBytes == 0 {
			t.Fatalf("%s meta incomplete: %+v", method, a)
		}
	}
}

func TestArtifactServiceDeleteByID(t *testing.T) {
	db := databasetest.TemporarySQLite(t)
	s := artifacttest.New(t, db, 0).Store

	if err := s.DeleteByID(t.Context(), "ghost"); !errors.Is(err, attachments.ErrNotFound) {
		t.Fatalf("missing id: %v", err)
	}

	// Same-name Save after hard delete creates a new id.
	db.Create(&conversationschema.Conversation{ID: "r-rewrite", UserID: "alice"})
	oldID, err := s.Save("r-rewrite", "doc", "text", "v1")
	if err != nil {
		t.Fatal(err)
	}
	if err := s.DeleteByID(t.Context(), oldID); err != nil {
		t.Fatal(err)
	}
	newID, err := s.Save("r-rewrite", "doc", "text", "v2")
	if err != nil {
		t.Fatal(err)
	}
	if newID == oldID {
		t.Fatal("Save after delete should allocate a new id")
	}
	content, ok, err := s.LookupContent(t.Context(), "r-rewrite", "doc")
	if err != nil {
		t.Fatal(err)
	}
	if !ok || content != "v2" {
		t.Fatalf("rewrite get: %q %v", content, ok)
	}
}
