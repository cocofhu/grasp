package projects_test

import (
	"context"
	"path/filepath"
	"runtime"
	"sync/atomic"
	"testing"
	"time"

	"gorm.io/gorm"

	"github.com/cocofhu/grasp/internal/databasetest"
	executionapi "github.com/cocofhu/grasp/plugins/agent-loop/execution/api"
	"github.com/cocofhu/grasp/plugins/agent-loop/execution/session"
	"github.com/cocofhu/grasp/plugins/agent-loop/execution/session/sessiontest"
	conversationapi "github.com/cocofhu/grasp/plugins/conversation/records/api"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/sessionstate"
	"github.com/cocofhu/grasp/plugins/projects/workspaces/api"
	"github.com/cocofhu/grasp/plugins/storage/database"
)

func TestDeleteWhileRetrying(t *testing.T) {
	db, err := databasetest.OpenSQLiteTest(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = database.Close(db) })
	f := newFixtureWithDB(t, db)
	space := f.create(api.SpaceInput{Name: "Task"})
	pool, err := f.db.DB()
	if err != nil {
		t.Fatal(err)
	}
	if pool.Stats().MaxOpenConnections != 1 {
		t.Fatal("requires the standard SQLite single connection pool")
	}
	svc := session.Open(sessiontest.Stores(f.db, nil), nil, nil, nil)
	f.service.SetWorkspaceSessions(svc)
	row := conversationapi.Session{ID: "closed", UserID: "alice", ProjectID: f.root.ID, SpaceID: space.ID, Status: sessionstate.Closed}
	if err := svc.CreateSession(&row); err != nil {
		t.Fatal(err)
	}

	// Pause QueueTurn between its session read and its receipt read.
	var gate atomic.Bool
	first, resume := make(chan struct{}), make(chan struct{})
	if err := f.db.Callback().Query().After("gorm:query").Register("regression:read", func(tx *gorm.DB) {
		if tx.Statement.Table == "conversations" && gate.CompareAndSwap(false, true) {
			close(first)
			select {
			case <-resume:
			case <-time.After(5 * time.Second):
			}
		}
	}); err != nil {
		t.Fatal(err)
	}

	// Resume the sender while the removal transaction holds the only connection.
	var reached atomic.Bool
	wait := pool.Stats().WaitCount
	updated := make(chan struct{})
	if err := f.db.Callback().Update().After("gorm:update").Register("regression:update", func(tx *gorm.DB) {
		if changes, ok := tx.Statement.Dest.(map[string]any); ok && changes["removal_id"] != nil && reached.CompareAndSwap(false, true) {
			close(resume)
			for end := time.Now().Add(time.Second); pool.Stats().WaitCount <= wait && time.Now().Before(end); {
				runtime.Gosched()
			}
			close(updated)
		}
	}); err != nil {
		t.Fatal(err)
	}
	send, remove := make(chan error, 1), make(chan error, 1)
	go func() {
		_, err := svc.QueueTurn(row.ID, row.UserID, executionapi.TurnInput{ClientMessageID: "retry", Text: "message"})
		send <- err
	}()
	select {
	case <-first:
	case e := <-send:
		t.Fatalf("early return from QueueTurn: %v", e)
	case <-time.After(3 * time.Second):
		t.Fatal("initial query not reached")
	}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	go func() {
		_, err := f.service.DeleteSpace(ctx, row.UserID, row.ProjectID, row.SpaceID, api.DeleteInput{})
		remove <- err
	}()
	select {
	case <-updated:
	case e := <-remove:
		t.Fatalf("early return from DeleteSpace: %v", e)
	case <-time.After(4 * time.Second):
		t.Fatal("removal not reached")
	}
	waitForRemovalAndRetry(t, send, remove)
}

func waitForRemovalAndRetry(t *testing.T, send, remove <-chan error) {
	t.Helper()
	deadline := time.After(5 * time.Second)
	for send != nil || remove != nil {
		select {
		case err := <-remove:
			remove = nil
			if err != nil {
				t.Errorf("deleting a closed session: %v", err)
			}
		case err := <-send:
			send = nil
			if err == nil {
				t.Error("accepted input for a closed session")
			}
		case <-deadline:
			t.Fatal("DeleteSpace and QueueTurn are blocked by each other")
		}
	}
}
