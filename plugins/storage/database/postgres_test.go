package database_test

import (
	"errors"
	"net/url"
	"path/filepath"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"gorm.io/gorm"

	"github.com/cocofhu/grasp/internal/databasetest"
	"github.com/cocofhu/grasp/internal/plugintest"
	sessionapp "github.com/cocofhu/grasp/plugins/agent-loop/execution/session"
	"github.com/cocofhu/grasp/plugins/agent-loop/execution/session/sessiontest"
	"github.com/cocofhu/grasp/plugins/artifact/artifacttest"
	artifactschema "github.com/cocofhu/grasp/plugins/artifact/schema"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/attachments"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/chatref"
	conversationschema "github.com/cocofhu/grasp/plugins/conversation/records/schema"
	"github.com/cocofhu/grasp/plugins/identity/audit"
	auditapi "github.com/cocofhu/grasp/plugins/identity/audit/api"
	"github.com/cocofhu/grasp/plugins/storage/database"
	config "github.com/cocofhu/grasp/plugins/storage/settings"
)

func TestPostgresStartupWaitsForSchemaLock(t *testing.T) {
	dsn := databasetest.PostgresDSN(t)
	conn, err := pgx.Connect(t.Context(), dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = conn.Close(t.Context()) }()
	if _, err := conn.Exec(t.Context(), "SELECT pg_advisory_lock(hashtext('grasp.schema.startup'), hashtext(current_schema()::text))"); err != nil {
		t.Fatal(err)
	}
	uri, err := url.Parse(dsn)
	if err != nil {
		t.Fatal(err)
	}
	query := uri.Query()
	query.Set("lock_timeout", "300ms")
	uri.RawQuery = query.Encode()
	cfg := config.DatabaseConfig{Driver: "postgres", DSN: uri.String()}
	db, err := databasetest.OpenWithFiles(cfg, t.TempDir())
	if db != nil {
		_ = database.Close(db)
	}
	var pgErr *pgconn.PgError
	if !errors.As(err, &pgErr) || pgErr.Code != "55P03" {
		t.Fatalf("startup should wait for the schema lock: %v", err)
	}
	var exists bool
	if err := conn.QueryRow(t.Context(), "SELECT to_regclass('sandboxes') IS NOT NULL").Scan(&exists); err != nil || exists {
		t.Fatalf("sandboxes table created while schema lock was held: exists=%v err=%v", exists, err)
	}
}

func TestPostgresSearchMatchesSQLite(t *testing.T) {
	for _, driver := range []string{"sqlite", "postgres"} {
		t.Run(driver, func(t *testing.T) {
			dir := t.TempDir()
			cfg := databasetest.Config(config.DatabaseDriver(driver), filepath.Join(dir, "grasp.db"))
			if driver == "postgres" {
				cfg.DSN = databasetest.PostgresDSN(t)
			}
			db, err := databasetest.OpenWithFiles(cfg, filepath.Join(dir, "payloads"))
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = database.Close(db) })

			t.Run("conversation references", func(t *testing.T) {
				checkReferenceSearch(t, db)
			})

			t.Run("audit", func(t *testing.T) {
				checkAuditSearch(t, db)
			})

			t.Run("artifacts", func(t *testing.T) {
				checkArtifactSearch(t, db)
			})
		})
	}
}

func checkReferenceSearch(t *testing.T, db *gorm.DB) {
	t.Helper()
	plugintest.Requires(t, "reference")
	sessions := []conversationschema.Conversation{
		{ID: "wanted", UserID: "alice", Title: "CLI_100% report"},
		{ID: "wildcard", UserID: "alice", Title: "CLIX1000 report"},
		{ID: "other-user", UserID: "bob", Title: "CLI_100% report"},
	}
	if err := db.Create(&sessions).Error; err != nil {
		t.Fatal(err)
	}
	conversation := sessionapp.Open(sessiontest.Stores(db, nil), nil, nil, nil)
	plugins := plugintest.UseReferences(t, db, conversation.References)
	results, err := plugins.Searcher().SearchLaunchReferences(t.Context(), "alice", "", nil,
		chatref.ReferenceSearchQuery{Lane: "conversation", Query: "cli_100%"})
	if !plugintest.Selected("reference/conversation") {
		if err == nil {
			t.Fatal("unselected conversation search was available")
		}
		return
	}
	if err != nil {
		t.Fatal(err)
	}
	items := results.Items.([]chatref.ConversationCandidate)
	if len(items) != 1 || items[0].Target != "wanted" {
		t.Fatalf("Conversation reference search returned %+v", items)
	}
}

func checkAuditSearch(t *testing.T, db *gorm.DB) {
	t.Helper()
	audits := audit.New(db)
	audits.Record(auditapi.Record{
		Action: "project.save", ResourceType: "project", ResourceID: "Example",
		Summary: `Saved project/Example to C:\Workspace`,
	})
	for _, filter := range []auditapi.Filter{
		{Search: `c:\workspace`},
		{Resource: `c:\workspace`},
		{Resource: "project/example"},
		{Action: "PROJECT"},
	} {
		items, total, err := audits.ListPage(filter)
		if err != nil || total != 1 || len(items) != 1 {
			t.Errorf("audit filter %+v: total=%d rows=%d err=%v", filter, total, len(items), err)
		}
	}
}

func checkArtifactSearch(t *testing.T, db *gorm.DB) {
	t.Helper()
	if err := db.Create(&[]conversationschema.Conversation{{ID: "art", UserID: "alice"}, {ID: "private", UserID: "bob"}}).Error; err != nil {
		t.Fatal(err)
	}
	artifacts := []artifactschema.Artifact{
		{ID: "report", SessionID: "art", Name: "Report.md"},
		{ID: "foreign", SessionID: "private", Name: "Private.md"},
	}
	if err := db.Create(&artifacts).Error; err != nil {
		t.Fatal(err)
	}
	svc := artifacttest.New(t, db, 0).Store
	items, total, pageErr := svc.AllPage(t.Context(), attachments.Filter{UserID: "alice"}, 1, 10)
	if pageErr != nil {
		t.Fatal(pageErr)
	}
	if total != 1 || len(items) != 1 || items[0].ID != "report" {
		t.Errorf("artifact list: total=%d items=%+v", total, items)
	}
	localized := []artifactschema.Artifact{
		{ID: "upper", SessionID: "art", Name: "Ébauche.md"},
		{ID: "lower", SessionID: "art", Name: "ébauche.md"},
	}
	if err := db.Create(&localized).Error; err != nil {
		t.Fatal(err)
	}
	items, total, pageErr = svc.AllPage(t.Context(), attachments.Filter{UserID: "alice", Q: "Ébauche"}, 1, 10)
	if pageErr != nil {
		t.Fatal(pageErr)
	}
	if total != 1 || len(items) != 1 || items[0].ID != "lower" {
		t.Errorf("localized artifact search: total=%d items=%+v", total, items)
	}
}
