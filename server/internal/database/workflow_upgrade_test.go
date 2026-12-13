package database_test

import (
	"path/filepath"
	"testing"

	"gorm.io/gorm"

	"github.com/cocofhu/grasp/internal/config"
	"github.com/cocofhu/grasp/internal/database"
	"github.com/cocofhu/grasp/internal/databasetest"
	"github.com/cocofhu/grasp/internal/models"
)

var obsoleteWorkflowTables = []string{
	"gates", "react_conversations", "gate_share_links", "gate_share_nonces",
	"gate_share_preview_tickets", "gate_share_visitor_conversations",
}

// The old installation has no execution_version. The second upgrade simulates a
// retry after part of the DDL completed, with a live session already admitted.
func TestUpgradeLegacyWorkflowData(t *testing.T) {
	for _, driver := range []config.DatabaseDriver{config.DatabaseDriverSQLite, config.DatabaseDriverMySQL, config.DatabaseDriverPostgres} {
		t.Run(string(driver), func(t *testing.T) {
			cfg := config.DatabaseConfig{Driver: driver}
			root := t.TempDir()
			switch driver {
			case config.DatabaseDriverSQLite:
				cfg.Path = filepath.Join(root, "old.db")
			case config.DatabaseDriverMySQL:
				cfg.DSN = databasetest.MySQLDSN(t)
			case config.DatabaseDriverPostgres:
				cfg.DSN = databasetest.PostgresDSN(t)
			}
			open := func() *gorm.DB {
				db, err := databasetest.OpenWithFiles(cfg, filepath.Join(root, "payloads"))
				checkUpgrade(t, err)
				return db
			}
			db := open()
			for _, table := range obsoleteWorkflowTables {
				addRetiredTable(t, db, table)
			}
			old := []models.Run{
				{ID: "queued", Status: models.RunStatusQueued},
				{ID: "active", Status: models.RunStatusRunning},
				{ID: "waiting", Status: models.RunStatusWaitingHuman},
				{ID: "done", Status: models.RunStatusCompleted},
				{ID: "failed", Status: models.RunStatusFailed},
				{ID: "cancelled", Status: models.RunStatusCancelled},
			}
			for i := range old {
				checkUpgrade(t, db.Create(&old[i]).Error)
			}
			visit := models.StateRun{RunID: "waiting", NodeID: "review", Status: models.NodeRunStatusCompleted, Iteration: 2, OutputMd: "preserved output"}
			product := models.Artifact{ID: "product", RunID: "waiting", NodeID: "review", Name: "plan.md", Kind: models.ArtifactKindMarkdown, Content: "persisted plan"}
			checkUpgrade(t, db.Create(&visit).Error)
			checkUpgrade(t, db.Create(&product).Error)
			checkUpgrade(t, db.Exec("ALTER TABLE runs DROP COLUMN execution_version").Error)
			checkUpgrade(t, db.Exec("ALTER TABLE runs DROP COLUMN session_flow").Error)
			checkUpgrade(t, database.Close(db))

			for attempt := 0; attempt < 3; attempt++ {
				db = open()
				assertUpgradedTables(t, db, attempt)
				assertUpgradedRuns(t, db, attempt, old)
				assertUpgradedHistory(t, db, visit, product)
				if attempt == 0 {
					checkUpgrade(t, db.Create(&models.Run{ID: "session", ExecutionVersion: models.RunExecutionSession, SessionID: "s1", Status: models.RunStatusWaitingHuman, SessionFlow: &models.RunSessionFlow{Owner: "initiator"}}).Error)
					addRetiredTable(t, db, "gate_share_links")
				} else {
					var current models.Run
					checkUpgrade(t, db.Take(&current, "id = ?", "session").Error)
					if current.Status != models.RunStatusWaitingHuman || current.SessionFlow == nil || current.SessionFlow.Owner != "initiator" || current.SessionID != "s1" {
						t.Fatal("upgrade changed the active session")
					}
				}
				checkUpgrade(t, database.Close(db))
			}
		})
	}
}

func addRetiredTable(t *testing.T, db *gorm.DB, name string) {
	t.Helper()
	checkUpgrade(t, db.Exec("CREATE TABLE "+name+" (id INTEGER PRIMARY KEY, run_id VARCHAR(64))").Error)
	checkUpgrade(t, db.Exec("INSERT INTO "+name+" (id, run_id) VALUES (?, ?)", 1, "waiting").Error)
}

func checkUpgrade(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func assertUpgradedTables(t *testing.T, db *gorm.DB, attempt int) {
	t.Helper()
	for _, table := range obsoleteWorkflowTables {
		if db.Migrator().HasTable(table) {
			t.Fatalf("attempt %d kept %s", attempt, table)
		}
	}
	for _, table := range []string{"embed_tickets", "embed_sessions"} {
		if !db.Migrator().HasTable(table) {
			t.Fatalf("lost authenticated drawer table %s", table)
		}
	}
}

func assertUpgradedRuns(t *testing.T, db *gorm.DB, attempt int, old []models.Run) {
	t.Helper()
	for _, before := range old {
		var run models.Run
		checkUpgrade(t, db.Take(&run, "id = ?", before.ID).Error)
		want := before.Status
		if !want.IsTerminal() {
			want = models.RunStatusCancelled
		}
		if run.Status != want || run.ExecutionVersion != models.RunExecutionLegacy {
			t.Fatalf("attempt %d run %s: status %s, version %d", attempt, run.ID, run.Status, run.ExecutionVersion)
		}
	}
}

func assertUpgradedHistory(t *testing.T, db *gorm.DB, visit models.StateRun, product models.Artifact) {
	t.Helper()
	var saved models.StateRun
	var art models.Artifact
	checkUpgrade(t, db.Take(&saved, visit.ID).Error)
	checkUpgrade(t, db.Take(&art, "id = ?", product.ID).Error)
	if saved.Iteration != visit.Iteration || saved.Status != visit.Status || saved.OutputMd != visit.OutputMd || art.Content != product.Content || art.RunID != saved.RunID {
		t.Fatal("legacy visit or artifact changed")
	}
}
