package audit

import (
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/cocofhu/grasp/internal/audit/api"
	"github.com/cocofhu/grasp/internal/audit/audittest"
	"github.com/cocofhu/grasp/internal/databasetest"
	"github.com/cocofhu/grasp/internal/textutil"
)

func openAudit(t *testing.T, name string) *Service {
	t.Helper()
	db, err := databasetest.OpenSQLiteTest(filepath.Join(t.TempDir(), name+".db"))
	if err != nil {
		t.Fatal(err)
	}
	return New(db)
}

func TestFormatAuditText(t *testing.T) {
	txt := FormatAuditText([]api.Event{{
		Actor: "alice", Action: "workspace.config", ResourceType: "workspace", ResourceID: "workspace",
		Outcome: "ok", Summary: "upd", OccurredAt: time.Now(),
		Payload: map[string]any{"token": textutil.SecretMask},
	}})
	if !strings.Contains(txt, "alice") || !strings.Contains(txt, "workspace.config") {
		t.Fatalf("text export missing fields: %s", txt)
	}
}

func TestListFacetsRunsAndResources(t *testing.T) {
	audittest.CheckFacets(t, openAudit(t, "audit-facets"))
}

func TestListFilterByRunIDIncludesMCP(t *testing.T) {
	audittest.CheckRunFilter(t, openAudit(t, "audit-run"))
}
