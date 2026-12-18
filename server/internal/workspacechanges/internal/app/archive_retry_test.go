package app

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/cocofhu/grasp/internal/databasetest"
	"github.com/cocofhu/grasp/internal/workspacechanges/internal/store"
)

func TestCleanupRetainsFailedArchiveAndContinuesWithNextEntry(t *testing.T) {
	db := databasetest.TemporarySQLite(t)
	s := New(db, 0, testOwners(db))
	ctx := t.Context()
	// A malformed id must never resolve to a filesystem path.
	const badID = "../bad"
	if _, err := s.stageArchive(ctx, badID); err == nil {
		t.Fatal("invalid archive accepted")
	}
	if err := retireArchives(db, []string{badID}); err != nil {
		t.Fatal(err)
	}
	id := uuid.NewString()
	if err := retireArchives(db, []string{id}); err != nil {
		t.Fatal(err)
	}
	canceled, cancel := context.WithCancel(ctx)
	cancel()
	if err := s.collectArchives(canceled); !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled collection: %v", err)
	}
	if err := s.collectArchives(ctx); err != nil {
		t.Fatal(err)
	}
	var left []store.WorkspaceChangeGarbage
	if err := db.Find(&left).Error; err != nil {
		t.Fatal(err)
	}
	if len(left) != 1 || left[0].ID != badID || left[0].ReadyAt.After(time.Now()) {
		t.Fatalf("only failed cleanup should still be pending: %+v", left)
	}
}
