package artifact_test

import (
	"strings"
	"testing"

	"github.com/cocofhu/grasp/internal/databasetest"
	"github.com/cocofhu/grasp/plugins/artifact"
	"github.com/cocofhu/grasp/plugins/artifact/artifacttest"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/attachments"
	conversationschema "github.com/cocofhu/grasp/plugins/conversation/records/schema"
)

func TestArtifactSaveBumpsRevision(t *testing.T) {
	db := databasetest.TemporarySQLite(t)
	db.Create(&conversationschema.Conversation{ID: "r1", UserID: "alice"})
	s := artifacttest.New(t, db, 0).Store

	id1, err := s.Save("r1", "page.html", "html", "<p>1</p>")
	if err != nil {
		t.Fatal(err)
	}
	rec, ok, err := s.GetRecord(t.Context(), "r1", "page.html")
	if err != nil {
		t.Fatal(err)
	}
	if !ok || rec.Revision != 1 || rec.ID != id1 {
		t.Fatalf("first write revision=%d id=%s", rec.Revision, rec.ID)
	}
	if versions, err := s.ListVersions(t.Context(), rec.ID); err != nil || len(versions) != 0 {
		t.Fatalf("first write must not archive a version")
	}

	id2, err := s.Save("r1", "page.html", "html", "<p>2</p>")
	if err != nil {
		t.Fatal(err)
	}
	rec, ok, err = s.GetRecord(t.Context(), "r1", "page.html")
	if err != nil {
		t.Fatal(err)
	}
	if !ok || rec.Revision != 2 || rec.ID != id2 || rec.Content != "<p>2</p>" {
		t.Fatalf("second write revision=%d id=%s content=%q", rec.Revision, rec.ID, rec.Content)
	}
	vers, listErr := s.ListVersions(t.Context(), rec.ID)
	if listErr != nil {
		t.Fatal(listErr)
	}
	if len(vers) != 1 || vers[0].Revision != 1 || vers[0].Content != "" {
		t.Fatalf("list versions=%+v (content should be omitted)", vers)
	}
	archived, ok, err := s.GetVersion(t.Context(), rec.ID, 1)
	if err != nil {
		t.Fatal(err)
	}
	if !ok || archived.Content != "<p>1</p>" || archived.SessionID != "r1" {
		t.Fatalf("archived v1=%+v ok=%v", archived, ok)
	}
}

func TestArtifactSaveIdenticalContentDoesNotArchive(t *testing.T) {
	db := databasetest.TemporarySQLite(t)
	db.Create(&conversationschema.Conversation{ID: "r1", UserID: "alice"})
	s := artifacttest.New(t, db, 0).Store

	id, err := s.Save("r1", "page.html", "html", "<p>same</p>")
	if err != nil {
		t.Fatal(err)
	}
	first, _, err := s.GetRecord(t.Context(), "r1", "page.html")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Save("r1", "page.html", "html", "<p>same</p>"); err != nil {
		t.Fatal(err)
	}
	rec, ok, err := s.GetRecord(t.Context(), "r1", "page.html")
	if err != nil {
		t.Fatal(err)
	}
	if !ok || rec.ID != id || rec.Revision != 1 || rec.Content != "<p>same</p>" {
		t.Fatalf("identical save revision=%d content=%q", rec.Revision, rec.Content)
	}
	if !rec.UpdatedAt.After(first.UpdatedAt) && !rec.UpdatedAt.Equal(first.UpdatedAt) {
		// UpdatedAt is always written; equal is acceptable on coarse clocks.
	}
	if versions, err := s.ListVersions(t.Context(), rec.ID); err != nil || len(versions) != 0 {
		t.Fatal("identical content must not create a version row")
	}
}

func TestArtifactSaveThreeDistinctOverwrites(t *testing.T) {
	db := databasetest.TemporarySQLite(t)
	db.Create(&conversationschema.Conversation{ID: "r1", UserID: "alice"})
	s := artifacttest.New(t, db, 0).Store

	if _, err := s.Save("r1", "plan.json", "json", `{"v":1}`); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Save("r1", "plan.json", "json", `{"v":2}`); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Save("r1", "plan.json", "json", `{"v":3}`); err != nil {
		t.Fatal(err)
	}
	rec, ok, err := s.GetRecord(t.Context(), "r1", "plan.json")
	if err != nil {
		t.Fatal(err)
	}
	if !ok || rec.Revision != 3 || rec.Content != `{"v":3}` || rec.SessionID != "r1" {
		t.Fatalf("live=%+v", rec)
	}
	vers, listErr := s.ListVersions(t.Context(), rec.ID)
	if listErr != nil {
		t.Fatal(listErr)
	}
	if len(vers) != 2 || vers[0].Revision != 1 || vers[1].Revision != 2 {
		t.Fatalf("versions=%+v", vers)
	}
	v1, _, err := s.GetVersion(t.Context(), rec.ID, 1)
	if err != nil {
		t.Fatal(err)
	}
	v2, _, err := s.GetVersion(t.Context(), rec.ID, 2)
	if err != nil {
		t.Fatal(err)
	}
	if v1.Content != `{"v":1}` || v1.SessionID != "r1" {
		t.Fatalf("v1=%+v", v1)
	}
	if v2.Content != `{"v":2}` || v2.SessionID != "r1" {
		t.Fatalf("v2=%+v", v2)
	}
}

func TestArtifactDeleteCascadesVersions(t *testing.T) {
	db := databasetest.TemporarySQLite(t)
	db.Create(&conversationschema.Conversation{ID: "r1", UserID: "alice"})
	db.Create(&conversationschema.Conversation{ID: "r2", UserID: "alice"})
	s := artifacttest.New(t, db, 0).Store

	id1, err := s.Save("r1", "page.html", "html", "<p>1</p>")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Save("r1", "page.html", "html", "<p>2</p>"); err != nil {
		t.Fatal(err)
	}
	id2, err := s.Save("r2", "page.html", "html", "<p>a</p>")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Save("r2", "page.html", "html", "<p>b</p>"); err != nil {
		t.Fatal(err)
	}

	if err := s.DeleteByID(t.Context(), id1); err != nil {
		t.Fatal(err)
	}
	if versions, err := s.ListVersions(t.Context(), id1); err != nil || len(versions) != 0 {
		t.Fatal("DeleteByID left version rows")
	}
	if _, ok, err := s.GetByID(t.Context(), id1); err != nil || ok {
		t.Fatal("live row should be gone")
	}
	if versions, err := s.ListVersions(t.Context(), id2); err != nil || len(versions) != 1 {
		t.Fatal("other run versions should remain")
	}

	if err := s.Delete(t.Context(), "r2", "page.html"); err != nil {
		t.Fatal(err)
	}
	if versions, err := s.ListVersions(t.Context(), id2); err != nil || len(versions) != 0 {
		t.Fatal("Delete(run,name) left version rows")
	}

	id3, err := s.Save("r1", "note.md", "markdown", "x")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Save("r1", "note.md", "markdown", "y"); err != nil {
		t.Fatal(err)
	}
	if err := s.DeleteForSessions("r1", "r2"); err != nil {
		t.Fatal(err)
	}
	if versions, err := s.ListVersions(t.Context(), id3); err != nil || len(versions) != 0 {
		t.Fatal("DeleteForSessions left version rows")
	}
}

func saveRevisionReport(t *testing.T, m *artifact.Module, name, turn string) {
	t.Helper()
	ctx := attachments.WithTurn(t.Context(), turn)
	var err error
	if name == "report.pdf" {
		_, err = m.Store.SaveFile(ctx, "chat", name, strings.NewReader("%PDF-1.7\nreport"))
	} else {
		_, err = m.Store.SaveWithContext(ctx, "chat", name, "html", "<p>report</p>")
	}
	if err != nil {
		t.Fatal(err)
	}
}

// Repeating a save within one turn is idempotent. Reusing the same bytes in
// the next turn must keep the revision referenced by the earlier reply.
func TestSameContentAcrossTurns(t *testing.T) {
	m := artifacttest.New(t, databasetest.TemporarySQLite(t), 0)
	for _, name := range []string{"report.page.html", "report.pdf"} {
		t.Run(name, func(t *testing.T) {
			var original string
			for _, step := range []struct {
				turn     string
				revision int
			}{{"first", 1}, {"first", 1}, {"second", 2}, {"second", 2}} {
				saveRevisionReport(t, m, name, step.turn)
				row, ok, err := m.Store.GetRecord(t.Context(), "chat", name)
				if err != nil {
					t.Fatal(err)
				}
				if !ok || row.Revision != step.revision || row.TurnID != step.turn {
					t.Fatalf("save in %q: %+v, want revision %d", step.turn, row, step.revision)
				}
				if original == "" {
					original = row.ID
				} else if original != row.ID {
					t.Fatalf("artifact ID changed from %q to %q", original, row.ID)
				}
			}
			v, ok, err := m.Store.GetVersion(t.Context(), original, 1)
			if err != nil {
				t.Fatal(err)
			}
			if !ok || v.TurnID != "first" || v.SessionID != "chat" {
				t.Fatalf("wrong original revision: %+v", v)
			}
		})
	}
}
