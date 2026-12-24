package artifact_test

import (
	"testing"

	"github.com/cocofhu/grasp/internal/databasetest"
	"github.com/cocofhu/grasp/plugins/artifact/artifacttest"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/attachments"
	conversationschema "github.com/cocofhu/grasp/plugins/conversation/records/schema"
)

func TestSessionArtifactsHaveNoReservedNames(t *testing.T) {
	db := databasetest.TemporarySQLite(t)
	svc := artifacttest.New(t, db, 0).Store
	sessionID := "run-vis"
	db.Create(&conversationschema.Conversation{ID: sessionID, UserID: "alice"})
	for _, name := range []string{"research.json", "feedback_index.json", "feedback.clarify.c1.i1.json", "plan.json"} {
		if _, err := svc.Save(sessionID, name, "json", `{"name":"`+name+`"}`); err != nil {
			t.Fatal(err)
		}
	}

	listed := map[string]bool{}
	rows, err := svc.List(t.Context(), sessionID)
	if err != nil {
		t.Fatal(err)
	}
	for _, a := range rows {
		listed[a.Name] = true
	}
	if !listed["research.json"] || !listed["plan.json"] {
		t.Fatalf("formal products missing: %+v", listed)
	}
	if !listed["feedback_index.json"] || !listed["feedback.clarify.c1.i1.json"] {
		t.Fatalf("list omitted feedback files: %+v", listed)
	}
	if _, ok, err := svc.LookupContent(t.Context(), sessionID, "feedback_index.json"); err != nil || !ok {
		t.Fatal("get by feedback name must succeed")
	}
	if _, ok, err := svc.LookupContent(t.Context(), sessionID, "feedback.clarify.c1.i1.json"); err != nil || !ok {
		t.Fatal("get by feedback round name must succeed")
	}
	if body, ok, err := svc.LookupContent(t.Context(), sessionID, "research.json"); err != nil || !ok || body == "" {
		t.Fatal("formal product must still be readable")
	}

	page, total, pageErr := svc.AllPage(t.Context(), attachments.Filter{UserID: "alice", Q: "feedback"}, 1, 20)
	if pageErr != nil {
		t.Fatal(pageErr)
	}
	if total != 2 || len(page) != 2 {
		t.Fatalf("search should find feedback files: total=%d page=%d", total, len(page))
	}
	page, total, pageErr = svc.AllPage(t.Context(), attachments.Filter{UserID: "alice", Q: "research"}, 1, 20)
	if pageErr != nil {
		t.Fatal(pageErr)
	}
	if total != 1 || len(page) != 1 || page[0].Name != "research.json" {
		t.Fatalf("formal search: total=%d page=%+v", total, page)
	}
	bySession, err := svc.BySession(t.Context(), sessionID)
	if err != nil {
		t.Fatal(err)
	}
	if len(bySession) != 4 {
		t.Fatalf("BySession len=%d, want 4 products", len(bySession))
	}
}
