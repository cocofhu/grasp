package audit

import (
	"path/filepath"
	"testing"

	"github.com/cocofhu/grasp/internal/databasetest"
	"github.com/cocofhu/grasp/plugins/identity/audit/audittest"
)

func openAudit(t *testing.T, name string) *Service {
	t.Helper()
	db, err := databasetest.OpenSQLiteTest(filepath.Join(t.TempDir(), name+".db"))
	if err != nil {
		t.Fatal(err)
	}
	return New(db)
}

func TestListFacetsSessionsAndResources(t *testing.T) {
	audittest.CheckFacets(t, openAudit(t, "audit-facets"))
}

func TestListFilterBySessionIDIncludesMCP(t *testing.T) {
	audittest.CheckSessionFilter(t, openAudit(t, "audit-run"))
}
