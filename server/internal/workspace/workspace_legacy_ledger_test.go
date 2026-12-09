package workspace_test

import (
	"path/filepath"
	"testing"

	"github.com/cocofhu/grasp/internal/databasetest"
	"github.com/cocofhu/grasp/internal/models"
	"github.com/cocofhu/grasp/internal/tokenledger/ledgertest"
	"github.com/cocofhu/grasp/internal/workspace"
)

func TestWorkspaceTokenBreakdownIncludesLegacySourceInWorkflow(t *testing.T) {
	db, err := databasetest.OpenSQLiteTest(filepath.Join(t.TempDir(), "legacy_tokens.db"))
	if err != nil {
		t.Fatal(err)
	}
	if err := ledgertest.CreateEvents(db, []ledgertest.Event{
		{Source: models.TokenLedgerSource("legacy-workflow"), InputTokens: 31},
		{Source: models.TokenLedgerSourceSolo, InputTokens: 17},
	}); err != nil {
		t.Fatal(err)
	}
	breakdown := workspace.New(db).TokenBreakdown()
	if breakdown.Total == nil || *breakdown.Total != 48 || breakdown.Workflow == nil || *breakdown.Workflow != 31 {
		t.Fatalf("workspace totals = %+v, want total 48 and workflow 31", breakdown)
	}
}
