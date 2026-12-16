package soloflow

import (
	"context"
	"errors"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/cocofhu/grasp/internal/config"
	"github.com/cocofhu/grasp/internal/database"
	"github.com/cocofhu/grasp/internal/databasetest"
	"github.com/cocofhu/grasp/internal/models"
	"github.com/cocofhu/grasp/internal/sandbox"
	"github.com/cocofhu/grasp/internal/solo"
	"gorm.io/gorm"
)

func TestResidentRoutePersistence(t *testing.T) {
	for _, fixture := range []struct {
		driver config.DatabaseDriver
		dsn    func(*testing.T) string
	}{
		{config.DatabaseDriverSQLite, nil},
		{config.DatabaseDriverMySQL, databasetest.MySQLDSN},
		{config.DatabaseDriverPostgres, databasetest.PostgresDSN},
	} {
		t.Run(string(fixture.driver), func(t *testing.T) {
			root := t.TempDir()
			cfg := config.DatabaseConfig{Driver: fixture.driver, Path: filepath.Join(root, "route.db")}
			if fixture.dsn != nil {
				cfg.DSN = fixture.dsn(t)
			}
			db, err := databasetest.OpenWithFiles(cfg, filepath.Join(root, "files"))
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() {
				if err := database.Close(db); err != nil {
					t.Error(err)
				}
			})
			characterizeRoutePersistence(t, db)
		})
	}
}

type routeUpdate struct {
	query string
	args  []any
}

func characterizeRoutePersistence(t *testing.T, db *gorm.DB) {
	t.Helper()
	const sandboxID uint = 7
	const otherSandboxID uint = 8
	const threadID = "route-session"
	const otherThreadID = "other-session"
	initial := time.Date(2026, time.January, 3, 1, 0, 0, 0, time.UTC)
	now := initial.Add(time.Minute)
	for _, row := range []any{
		&models.Sandbox{ID: sandboxID, Name: "solo-route", ThreadID: threadID, Host: "old.example", ACPPort: 3001,
			Purpose: models.SandboxPurposeSolo, Status: models.SandboxStatusRunning, ModelBindingFingerprint: "old-model", UpdatedAt: initial},
		&models.SoloSession{ID: threadID, SandboxID: sandboxID, Status: models.SoloStatusRunning, UpdatedAt: initial},
		&models.SoloSession{ID: otherThreadID, SandboxID: sandboxID, Status: models.SoloStatusRunning, UpdatedAt: initial},
	} {
		if err := db.Create(row).Error; err != nil {
			t.Fatalf("seed %T: %v", row, err)
		}
	}
	type markerKey struct{}
	ctx := context.WithValue(t.Context(), markerKey{}, "stored statement context")
	stored := db.WithContext(ctx).Session(&gorm.Session{NowFunc: func() time.Time { return now }})
	records := NewResidentRouteRecords(stored, sandbox.NewRecords(stored), solo.NewRecords(stored))
	var updates []routeUpdate
	var failSolo bool
	failure := errors.New("last Solo route update failed")
	if err := db.Callback().Update().Before("gorm:update").Register("test:solo_route_context", func(tx *gorm.DB) {
		if got := tx.Statement.Context.Value(markerKey{}); got != ctx.Value(markerKey{}) {
			t.Errorf("route update lost its GORM statement context value: %v", got)
		}
		if failSolo && tx.Statement.Table == "solo_sessions" {
			assertRouteSandbox(t, tx.Session(&gorm.Session{NewDB: true}), sandboxID, "new.example", 3002, "new-model", now)
			_ = tx.AddError(failure)
		}
	}); err != nil {
		t.Fatal(err)
	}
	if err := db.Callback().Update().After("gorm:update").Register("test:capture_solo_route_update", func(tx *gorm.DB) {
		if tx.Statement.SQL.Len() > 0 {
			updates = append(updates, routeUpdate{tx.Statement.SQL.String(), append([]any(nil), tx.Statement.Vars...)})
		}
	}); err != nil {
		t.Fatal(err)
	}

	sandboxUpdate := func(id uint) routeUpdate {
		return routeUpdate{"UPDATE sandboxes SET acp_port=?,host=?,model_binding_fingerprint=?,updated_at=? WHERE id = ?",
			[]any{3002, "new.example", "new-model", now, id}}
	}
	soloUpdate := func(id uint) routeUpdate {
		return routeUpdate{"UPDATE solo_sessions SET model_context_pending=?,updated_at=? WHERE id = ? AND sandbox_id = ?",
			[]any{true, now, threadID, id}}
	}
	checkUpdates := func(step string, want ...routeUpdate) {
		t.Helper()
		assertResidentRouteUpdates(t, step, updates, want)
		updates = nil
	}
	assertSessions := func(pending bool, updatedAt time.Time) {
		t.Helper()
		for _, want := range []struct {
			id      string
			pending bool
			updated time.Time
		}{
			{threadID, pending, updatedAt},
			{otherThreadID, false, initial},
		} {
			var row models.SoloSession
			if err := db.First(&row, "id = ?", want.id).Error; err != nil {
				t.Fatal(err)
			}
			if row.ModelContextPending != want.pending || !row.UpdatedAt.Equal(want.updated) {
				t.Errorf("session %s pending=%t at %s, want %t at %s", want.id, row.ModelContextPending, row.UpdatedAt, want.pending, want.updated)
			}
		}
	}
	saveRoute := func(id uint) error {
		return records.saveRoute(id, threadID, "new-model", "new.example", 3002, "en")
	}
	checkRollback := func(step string, pending bool, markedAt time.Time) {
		t.Helper()
		failSolo = true
		if err := saveRoute(sandboxID); !errors.Is(err, failure) {
			t.Fatalf("%s error = %v, want %v", step, err, failure)
		}
		failSolo = false
		checkUpdates(step, sandboxUpdate(sandboxID))
		assertRouteSandbox(t, db, sandboxID, "old.example", 3001, "old-model", initial)
		assertSessions(pending, markedAt)
	}

	checkRollback("rollback", false, initial)
	now = now.Add(time.Minute)
	if err := records.markHandoff(sandboxID, threadID); err != nil {
		t.Fatal(err)
	}
	checkUpdates("independent-mark", soloUpdate(sandboxID))
	assertRouteSandbox(t, db, sandboxID, "old.example", 3001, "old-model", initial)
	assertSessions(true, now)
	markedAt := now
	now = now.Add(time.Minute)
	checkRollback("premarked-rollback", true, markedAt)
	if err := saveRoute(sandboxID); err != nil {
		t.Fatal(err)
	}
	checkUpdates("commit", sandboxUpdate(sandboxID), soloUpdate(sandboxID))
	assertRouteSandbox(t, db, sandboxID, "new.example", 3002, "new-model", now)
	assertSessions(true, now)
	committedAt := now
	now = now.Add(time.Minute)
	if err := saveRoute(otherSandboxID); err != nil {
		t.Fatalf("no matching rows: %v", err)
	}
	checkUpdates("no-match", sandboxUpdate(otherSandboxID), soloUpdate(otherSandboxID))
	assertRouteSandbox(t, db, sandboxID, "new.example", 3002, "new-model", committedAt)
	assertSessions(true, committedAt)
}

func assertResidentRouteUpdates(t *testing.T, step string, updates, want []routeUpdate) {
	t.Helper()
	if len(updates) != len(want) {
		t.Fatalf("%s statements = %v, want %v", step, updates, want)
	}
	unquote := strings.NewReplacer("`", "", `"`, "", "$1", "?", "$2", "?", "$3", "?", "$4", "?", "$5", "?")
	for i, update := range updates {
		t.Logf("SQL %s %s %v", step, update.query, update.args)
		update.query = unquote.Replace(update.query)
		if !reflect.DeepEqual(update, want[i]) {
			t.Errorf("%s statement %d = %v, want %v", step, i+1, update, want[i])
		}
	}
}

func assertRouteSandbox(t *testing.T, db *gorm.DB, id uint, host string, port int, fingerprint string, updatedAt time.Time) {
	t.Helper()
	var row models.Sandbox
	if err := db.First(&row, id).Error; err != nil {
		t.Fatal(err)
	}
	if row.Host != host || row.ACPPort != port || row.ModelBindingFingerprint != fingerprint || !row.UpdatedAt.Equal(updatedAt) {
		t.Errorf("route = %s:%d (%s) at %s, want %s:%d (%s) at %s",
			row.Host, row.ACPPort, row.ModelBindingFingerprint, row.UpdatedAt, host, port, fingerprint, updatedAt)
	}
}
