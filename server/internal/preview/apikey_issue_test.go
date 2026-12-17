package preview_test

import (
	"path/filepath"
	"testing"

	previewtest "github.com/cocofhu/grasp/internal/preview/previewtest"

	"github.com/cocofhu/grasp/internal/databasetest"
	"github.com/cocofhu/grasp/internal/models"
)

func TestIssueServiceCRUD(t *testing.T) {
	db, err := databasetest.OpenSQLiteTest(filepath.Join(t.TempDir(), "issue.db"))
	if err != nil {
		t.Fatal(err)
	}
	run := models.Run{ID: "run-1", WorkflowID: "wf-1", WorkflowName: "Demo", Status: "running"}
	if err := db.Create(&run).Error; err != nil {
		t.Fatal(err)
	}
	svc := previewtest.NewIssues(db, nil)

	iss, err := svc.Create("run-1", "preview", "broken btn", "#ok", 3000, nil)
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	if iss.ID == "" || iss.WorkflowID != "wf-1" || iss.Status != "open" {
		t.Fatalf("issue = %+v", iss)
	}
	list := svc.ListByRunNode("run-1", "preview")
	if len(list) != 1 {
		t.Fatalf("List = %d", len(list))
	}
	if err := svc.Delete("run-1", "preview", iss.ID); err != nil {
		t.Fatalf("Delete: %v", err)
	}
	if len(svc.ListByRunNode("run-1", "preview")) != 0 {
		t.Fatal("expected empty after delete")
	}
}
