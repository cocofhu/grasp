package reporting

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/cocofhu/grasp/internal/databasetest"
	ledgerapi "github.com/cocofhu/grasp/plugins/identity/usage/api"
	"github.com/cocofhu/grasp/plugins/identity/usage/ledgertest"
)

func TestTokenAccountingDistinguishesMissingZeroAndProvisionalReports(t *testing.T) {
	db, err := databasetest.OpenSQLiteTest(filepath.Join(t.TempDir(), "accounting.db"))
	if err != nil {
		t.Fatal(err)
	}
	w := New(db)
	d := NewDashboard(db, true)
	now := time.Date(2026, 8, 12, 12, 0, 0, 0, time.UTC)
	writer := ledgertest.Writer(db)
	entry := ledgerapi.Entry{ID: "missing", At: now, Source: ledgerapi.SourceConversation}
	writer.Record(t.Context(), entry)
	assertStatus := func(wantTokens *int64, incomplete bool) {
		t.Helper()
		status, err := d.PlatformStatus(context.Background(), PlatformStatusQuery{Timezone: "UTC", Now: now})
		if err != nil {
			t.Fatal(err)
		}
		if (status.CumulativeTokens == nil) != (wantTokens == nil) || wantTokens != nil && *status.CumulativeTokens != *wantTokens || status.Accounting.Incomplete != incomplete {
			t.Fatalf("platform=%+v expected=%v incomplete=%v", status, wantTokens, incomplete)
		}
		global, err := w.GlobalTokenStats(context.Background(), GlobalTokenStatsQuery{Window: TokenStatsWindowAll, Timezone: "UTC", Now: now})
		if err != nil {
			t.Fatal(err)
		}
		if global.Accounting.Incomplete != incomplete {
			t.Fatalf("global=%+v", global.Accounting)
		}
	}
	assertStatus(nil, true)
	entry.Usage = &ledgerapi.Usage{}
	writer.Record(t.Context(), entry)
	zero := int64(0)
	assertStatus(&zero, false)
	entry.ID = "provisional"
	entry.Usage = &ledgerapi.Usage{InputTokens: 7}
	entry.Partial = true
	writer.Record(t.Context(), entry)
	seven := int64(7)
	assertStatus(&seven, true)
	entry.Usage = &ledgerapi.Usage{InputTokens: 19}
	entry.Partial = false
	writer.Record(t.Context(), entry)
	nineteen := int64(19)
	assertStatus(&nineteen, false)
}

func TestPlatformStatusReturnsDatabaseError(t *testing.T) {
	db, err := databasetest.OpenSQLiteTest(filepath.Join(t.TempDir(), "closed.db"))
	if err != nil {
		t.Fatal(err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	if err := sqlDB.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err := NewDashboard(db, true).PlatformStatus(context.Background(), PlatformStatusQuery{}); err == nil {
		t.Fatal("database failure must not become zero activity or missing token values")
	}
}
