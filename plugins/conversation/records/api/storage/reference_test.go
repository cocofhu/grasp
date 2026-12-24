package storage

import (
	"context"
	"errors"
	"testing"

	"github.com/cocofhu/grasp/internal/databasetest"
	conversationschema "github.com/cocofhu/grasp/plugins/conversation/records/schema"
)

func TestCanceledReferenceReads(t *testing.T) {
	db := databasetest.TemporarySQLite(t)
	if err := db.Create(&conversationschema.Conversation{ID: "demo", UserID: "alice", Title: "visible"}).Error; err != nil {
		t.Fatal(err)
	}
	index := ReferenceIndex(db)
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := index.ReferenceTarget(ctx, "alice", "demo"); !errors.Is(err, context.Canceled) {
		t.Fatalf("target: %v", err)
	}
	if rows, err := index.ReferenceCandidates(ctx, "alice", "", "visible", 1); !errors.Is(err, context.Canceled) || rows != nil {
		t.Fatalf("candidates: %v %v", rows, err)
	}
	if _, _, err := index.PinnedReferenceAnchor(ctx, "demo"); !errors.Is(err, context.Canceled) {
		t.Fatalf("anchor: %v", err)
	}
}
