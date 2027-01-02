package audit

import (
	"testing"

	"github.com/cocofhu/grasp/internal/databasetest"
	"github.com/cocofhu/grasp/plugins/identity/audit/audittest"
)

func openAudit(t *testing.T, name string) *Service {
	t.Helper()
	db := databasetest.Temporary(t)
	return New(db)
}

func TestListFacetsSessionsAndResources(t *testing.T) {
	audittest.CheckFacets(t, openAudit(t, "audit-facets"))
}

func TestListFilterBySessionIDIncludesMCP(t *testing.T) {
	audittest.CheckSessionFilter(t, openAudit(t, "audit-run"))
}
