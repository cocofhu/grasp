package artifact_test

import (
	"context"
	"errors"
	"io"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/logger"

	"github.com/cocofhu/grasp/internal/databasetest"
	"github.com/cocofhu/grasp/plugins/artifact"
	artifactschema "github.com/cocofhu/grasp/plugins/artifact/schema"
	conversation "github.com/cocofhu/grasp/plugins/conversation/records/api/storage"
	conversationschema "github.com/cocofhu/grasp/plugins/conversation/records/schema"
	"github.com/cocofhu/grasp/plugins/storage/database"
	"github.com/cocofhu/grasp/plugins/storage/filestore"
	config "github.com/cocofhu/grasp/plugins/storage/settings"
)

type fileSaveTrace struct {
	logger.Interface
	statements []string
}

func (trace *fileSaveTrace) Trace(_ context.Context, _ time.Time, sql func() (string, int64), _ error) {
	if trace.statements != nil {
		statement, _ := sql()
		trace.statements = append(trace.statements, statement)
	}
}

func (trace *fileSaveTrace) record(t *testing.T, label string, save func() (artifactschema.Artifact, error)) (artifactschema.Artifact, error, []string) {
	t.Helper()
	trace.statements = []string{}
	row, err := save()
	statements := trace.statements
	trace.statements = nil
	for index, sql := range statements {
		t.Logf("SQL %s %02d %s", label, index+1, sql)
	}
	return row, err, statements
}

func withArtifactDatabases(t *testing.T, test func(*testing.T, config.DatabaseDriver, *gorm.DB, *fileSaveTrace)) {
	t.Helper()
	for _, driver := range []config.DatabaseDriver{databasetest.SQLiteDriver, config.DatabaseDriverMySQL, config.DatabaseDriverPostgres} {
		t.Run(string(driver), func(t *testing.T) {
			cfg := config.DatabaseConfig{Driver: driver}
			switch driver {
			case databasetest.SQLiteDriver:
				cfg.Connector = databasetest.SQLite(filepath.Join(t.TempDir(), "file-save.db")).Connector
			case config.DatabaseDriverMySQL:
				cfg.DSN = databasetest.MySQLDSN(t)
			case config.DatabaseDriverPostgres:
				cfg.DSN = databasetest.PostgresDSN(t)
			}
			db, err := databasetest.OpenWithFiles(cfg, t.TempDir())
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() {
				if err := database.Close(db); err != nil {
					t.Error(err)
				}
			})
			trace := &fileSaveTrace{Interface: logger.Discard}
			test(t, driver, db.Session(&gorm.Session{Logger: trace}), trace)
		})
	}
}

func seedFileSaveOwners(t *testing.T, db *gorm.DB) {
	t.Helper()
	if err := db.Create(&conversationschema.Conversation{ID: "trace-run", UserID: "owner"}).Error; err != nil {
		t.Fatal(err)
	}
}

func assertFileSaveSQL(t *testing.T, driver config.DatabaseDriver, tenantID, owner string, statements, writes []string) {
	t.Helper()
	literal := "'" + owner + "'"
	lock := " FOR UPDATE"
	if driver == databasetest.SQLiteDriver {
		lock = ""
	}
	expected := []string{"SELECT id FROM conversations WHERE id = " + literal + " AND conversations.tenant_id = '" + tenantID + "'" + lock}
	expected = append(expected, "SELECT * FROM artifacts WHERE session_id = "+literal+" AND name = 'trace.txt' ORDER BY artifacts.id LIMIT 1"+lock)
	for _, statement := range writes {
		expected = append(expected, strings.ReplaceAll(statement, "{owner}", literal))
	}
	if len(statements) != len(expected) {
		t.Fatalf("SQL count=%d, want %d", len(statements), len(expected))
	}
	unquoteIdentifiers := strings.NewReplacer("`", "", `"`, "")
	for index, sql := range statements {
		if driver == databasetest.SQLiteDriver {
			sql = strings.ReplaceAll(sql, `"`, "'")
		}
		sql = strings.TrimSpace(unquoteIdentifiers.Replace(sql))
		want := expected[index]
		switch {
		case strings.HasPrefix(want, "SELECT"):
			if sql != want {
				t.Errorf("SQL %02d = %s, want %s", index+1, sql, want)
			}
		case !strings.HasPrefix(sql, want):
			t.Errorf("SQL %02d = %s, want prefix %s", index+1, sql, want)
		}
	}
}

func TestArtifactFileSaveSQLAndRollback(t *testing.T) {
	withArtifactDatabases(t, testArtifactFileSaveSQLAndRollback)
}

func testArtifactFileSaveSQLAndRollback(t *testing.T, driver config.DatabaseDriver, db *gorm.DB, trace *fileSaveTrace) {
	t.Helper()
	seedFileSaveOwners(t, db)
	records := conversation.NewRecords(db)
	module, err := artifact.New(artifact.Inputs{DB: db, LockSession: records.LockSession, ArtifactPins: records, ArtifactSessions: records.ArtifactSessions})
	if err != nil {
		t.Fatal(err)
	}
	store := module.Store
	save := func(owner, contents string) func() (artifactschema.Artifact, error) {
		return func() (artifactschema.Artifact, error) {
			return store.SaveFile(t.Context(), owner, "trace.txt", strings.NewReader(contents))
		}
	}

	create := []string{
		"UPDATE artifacts SET",
		"INSERT INTO artifacts",
	}
	for _, event := range []struct {
		label, owner, content string
		revision              int
		writes                []string
	}{
		{"file-run-create", "trace-run", "original", 1, create},
		{"file-run-identical", "trace-run", "original", 1, []string{"UPDATE artifacts SET private_file=true WHERE id ="}},
		{"file-run-replace", "trace-run", "updated", 2, []string{"INSERT INTO artifact_versions", "UPDATE artifacts SET"}},
	} {
		row, err, statements := trace.record(t, event.label, save(event.owner, event.content))
		if err != nil || row.Revision != event.revision || row.Content != "" || !row.PrivateFile {
			t.Fatalf("%s revision=%d content=%q private=%t error=%v", event.label, row.Revision, row.Content, row.PrivateFile, err)
		}
		if row.SessionID != event.owner {
			t.Fatalf("wrong session attribution %+v", row)
		}
		assertFileSaveSQL(t, driver, database.TenantID(db), event.owner, statements, event.writes)
	}

	failure := errors.New("trace final artifact update")
	if err := db.Callback().Update().Before("gorm:update").Register("trace:reject_final_artifact_update", func(tx *gorm.DB) {
		if tx.Statement.Table == "artifacts" {
			_ = tx.AddError(failure)
		}
	}); err != nil {
		t.Fatal(err)
	}
	failed, err, statements := trace.record(t, "file-replace-rollback", save("trace-run", "not committed"))
	if !errors.Is(err, failure) || failed.Revision != 3 || failed.Content != "" {
		t.Fatalf("failure returned revision=%d content=%q error=%v", failed.Revision, failed.Content, err)
	}
	assertFileSaveSQL(t, driver, database.TenantID(db), "trace-run", statements, []string{"INSERT INTO artifact_versions"})
	current, ok, err := store.GetByID(t.Context(), failed.ID)
	if err != nil {
		t.Fatal(err)
	}
	if !ok || current.Revision != 2 || current.SHA256 == failed.SHA256 {
		t.Fatalf("rollback left artifact=%+v", current)
	}
	versions, listErr := store.ListVersions(t.Context(), failed.ID)
	if listErr != nil {
		t.Fatal(listErr)
	}
	if len(versions) != 1 || versions[0].Revision != 1 {
		t.Fatalf("rollback left versions=%+v", versions)
	}
	blobs, err := filestore.FromDB(db)
	if err != nil {
		t.Fatal(err)
	}
	file, err := blobs.Open(t.Context(), failed.PathRef)
	if err != nil {
		t.Fatalf("open payload written before transaction: %v", err)
	}
	defer func() { _ = file.Close() }()
	if content, err := io.ReadAll(file); err != nil || string(content) != "not committed" {
		t.Fatalf("prewritten payload=%q error=%v", content, err)
	}
}
