package preview_test

import (
	"path/filepath"
	"testing"

	"github.com/cocofhu/grasp/internal/databasetest"
	previewtest "github.com/cocofhu/grasp/plugins/agent-loop/preview/previewtest"
)

func TestIssueServiceCRUD(t *testing.T) {
	db, err := databasetest.OpenSQLiteTest(filepath.Join(t.TempDir(), "issue.db"))
	if err != nil {
		t.Fatal(err)
	}
	svc := previewtest.NewIssues(db, nil)

	iss, err := svc.Create("session-1", "broken btn", "#ok", 3000, nil)
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	if iss.ID == "" || iss.SessionID != "session-1" || iss.Status != "open" {
		t.Fatalf("issue = %+v", iss)
	}
	list := svc.ListBySession("session-1")
	if len(list) != 1 {
		t.Fatalf("List = %d", len(list))
	}
	if err := svc.Delete("session-1", iss.ID); err != nil {
		t.Fatalf("Delete: %v", err)
	}
	if len(svc.ListBySession("session-1")) != 0 {
		t.Fatal("expected empty after delete")
	}
}
