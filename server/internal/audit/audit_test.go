package audit

import (
	"path/filepath"
	"testing"

	"github.com/cocofhu/grasp/internal/audit/audittest"
	"github.com/cocofhu/grasp/internal/databasetest"
)

func openAudit(t *testing.T, name string) *Service {
	t.Helper()
	db, err := databasetest.OpenSQLiteTest(filepath.Join(t.TempDir(), name+".db"))
	if err != nil {
		t.Fatal(err)
	}
	return New(db)
}

func TestListFacetsRunsAndResources(t *testing.T) {
	audittest.CheckFacets(t, openAudit(t, "audit-facets"))
}

func TestListFilterByRunIDIncludesMCP(t *testing.T) {
	audittest.CheckRunFilter(t, openAudit(t, "audit-run"))
}
