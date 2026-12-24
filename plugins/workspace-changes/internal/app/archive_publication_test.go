package app

import (
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"

	"github.com/cocofhu/grasp/internal/databasetest"
	changesapi "github.com/cocofhu/grasp/plugins/projects/workspaces/api/changes"
	"github.com/cocofhu/grasp/plugins/storage/filestore"
	"github.com/cocofhu/grasp/plugins/workspace-changes/internal/store"
)

func TestBaselineCleanupAndCommit(t *testing.T) {
	ctx := t.Context()
	db := databasetest.TemporarySQLite(t)
	publisher, collector := New(db, 0, testOwners(db)), New(db, 0, testOwners(db))
	blobs, err := filestore.FromDB(db)
	if err != nil {
		t.Fatal(err)
	}
	scope := changesapi.Scope{SpaceID: "review", Repos: []changesapi.Repo{{RepoDirName: "project"}}}
	base := store.WorkspaceChangeBaseline{SpaceID: scope.SpaceID, Trees: changesapi.Trees{"project": {Ref: "initial"}}}
	if err := db.Create(&base).Error; err != nil {
		t.Fatal(err)
	}
	// Model a publisher whose wall clock trails the collector by six minutes.
	// The baseline data, SQL operations and file backend are real.
	if err := db.Callback().Create().Before("gorm:create").Register("test:skew", func(tx *gorm.DB) {
		if r, ok := tx.Statement.Dest.(*store.WorkspaceChangeGarbage); ok {
			r.ReadyAt = r.ReadyAt.Add(-6 * time.Minute)
		}
	}); err != nil {
		t.Fatal(err)
	}
	id := uuid.NewString()
	stage, err := publisher.stageArchive(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	pack, _, err := blobs.PutBounded(stage, strings.NewReader("baseline pack"), filestore.Binary, 1024)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := blobs.Read(ctx, pack); err != nil {
		t.Fatal(err)
	}
	tree := base.Trees["project"]
	tree.Pack = pack
	base.Trees["project"] = tree
	base.ArchiveID = id
	// The other controller runs between writing the pack and publishing it.
	if err := collector.collectArchives(ctx); err != nil {
		t.Fatal(err)
	}
	if err := publisher.publishBaseline(ctx, scope, &base, id); err == nil {
		t.Fatal("late publication succeeded")
	}
	var current store.WorkspaceChangeBaseline
	if err := db.Where("space_id = ?", scope.SpaceID).Take(&current).Error; err != nil {
		t.Fatal(err)
	}
	if current.ArchiveID != "" || current.Trees["project"].Pack != "" {
		t.Fatal("baseline refers to deleted pack")
	}
}

func TestArchiveClaimAndPublicationExcludeEachOther(t *testing.T) {
	db := databasetest.TemporarySQLite(t)
	now, err := archiveTime(db)
	if err != nil {
		t.Fatal(err)
	}
	candidate := store.WorkspaceChangeGarbage{ID: uuid.NewString(), ReadyAt: now.Add(-time.Minute)}
	if err := db.Create(&candidate).Error; err != nil {
		t.Fatal(err)
	}
	if err := publishArchive(db, candidate.ID); err != nil {
		t.Fatal(err)
	}
	if claimed, err := claimArchive(db, candidate, now); err != nil || claimed {
		t.Fatalf("stale cleanup candidate claimed=%v err=%v", claimed, err)
	}
	candidate.ID = uuid.NewString()
	if err := db.Create(&candidate).Error; err != nil {
		t.Fatal(err)
	}
	if claimed, err := claimArchive(db, candidate, now); err != nil || !claimed {
		t.Fatalf("cleanup claim=%v err=%v", claimed, err)
	}
	if err := publishArchive(db, candidate.ID); err == nil {
		t.Fatal("published after cleanup claim")
	}
}
