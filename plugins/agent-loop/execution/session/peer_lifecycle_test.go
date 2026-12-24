package session

import (
	"sync"
	"sync/atomic"
	"testing"

	"gorm.io/gorm"

	"github.com/cocofhu/grasp/internal/databasetest"
	conversationapi "github.com/cocofhu/grasp/plugins/conversation/records/api"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/sessionstate"
	sandboxrecord "github.com/cocofhu/grasp/plugins/sandbox/records/api/record"
	"github.com/cocofhu/grasp/plugins/sandbox/records/api/sandboxstate"
	sandboxschema "github.com/cocofhu/grasp/plugins/sandbox/records/schema"
	"github.com/cocofhu/grasp/plugins/storage/database"
	config "github.com/cocofhu/grasp/plugins/storage/settings"
)

func TestStartupRejectsPreviousAllocationAndChat(t *testing.T) {
	db := newTestDB(t)
	svc := New(db, nil, nil, nil)
	sb := sandboxrecord.Resident{ID: 1, Name: "fresh", Status: sandboxstate.SandboxStatusError, Error: "new failure"}
	if err := db.Create((*sandboxschema.Sandbox)(&sb)).Error; err != nil {
		t.Fatal(err)
	}
	row := conversationapi.Session{ID: "chat", ChatID: "second", ChatVersion: 2, UserID: "alice", SandboxID: sb.ID, Status: sessionstate.Starting}
	if err := svc.CreateSession(&row); err != nil {
		t.Fatal(err)
	}
	old := sb
	old.Name = "previous"
	old.Error = "first failure"
	if svc.applyStartup(&row, &old) {
		t.Fatal("retired allocation changed current startup")
	}
	stale := row
	stale.ChatID = "first"
	stale.ChatVersion--
	if svc.applyStartup(&stale, &sb) {
		t.Fatal("previous chat changed current startup")
	}
	if !svc.applyStartup(&row, &sb) {
		t.Fatal("fresh allocation rejected")
	}
	got, err := svc.Load(row.ID)
	if err != nil || got.Status != sessionstate.Error || got.Error != sb.Error {
		t.Fatalf("missing current failure: %v", err)
	}
}

func TestConcurrentRetiredDeletes(t *testing.T) {
	t.Run("sqlite", func(t *testing.T) { checkRetiredDeletes(t, newTestDB(t)) })
	for driver, dsn := range map[config.DatabaseDriver]func(*testing.T) string{
		config.DatabaseDriverMySQL: databasetest.MySQLDSN, config.DatabaseDriverPostgres: databasetest.PostgresDSN,
	} {
		t.Run(string(driver), func(t *testing.T) {
			db, err := databasetest.OpenWithFiles(config.DatabaseConfig{Driver: driver, DSN: dsn(t)}, t.TempDir())
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = database.Close(db) })
			checkRetiredDeletes(t, db)
		})
	}
}

func checkRetiredDeletes(t *testing.T, db *gorm.DB) {
	t.Helper()
	var retired atomic.Int32
	var group sync.WaitGroup
	ready := make(chan struct{})
	for _, id := range []string{"first", "second"} {
		svc := New(db, nil, nil, nil)
		row := conversationapi.Session{ID: id, UserID: "alice", ProjectID: "project", SpaceID: "shared", Status: sessionstate.Closed, WorkspaceDeleted: true}
		if err := svc.CreateSession(&row); err != nil {
			t.Fatal(err)
		}
		svc.SetWorkspaceRetirement(func(tx *gorm.DB, ids []string) error {
			if len(ids) != 1 || ids[0] != row.SpaceID {
				t.Errorf("retiring %v", ids)
			}
			retired.Add(1)
			return nil
		})
		group.Go(func() {
			<-ready
			if err := svc.deleteSessionRows(t.Context(), &row); err != nil {
				t.Error(err)
			}
		})
	}
	close(ready)
	group.Wait()
	if got := retired.Load(); got != 1 {
		t.Fatalf("retired %d times", got)
	}
}
