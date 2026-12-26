package store_test

import (
	"errors"
	"fmt"
	"slices"
	"testing"
	"time"

	"github.com/cocofhu/grasp/internal/databasetest"
	"github.com/cocofhu/grasp/plugins/conversation/records/api"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/attachments"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/sessionstate"
	"github.com/cocofhu/grasp/plugins/conversation/records/internal/store"
	conversationschema "github.com/cocofhu/grasp/plugins/conversation/records/schema"
)

func TestArtifactSessionsKeepHistoryAndExcludeInternalSessions(t *testing.T) {
	db := databasetest.TemporarySQLite(t)
	records := store.NewRecords(db)
	seed := []conversationschema.Conversation{
		{ID: "current", UserID: "alice", Title: "Live", Status: sessionstate.Running},
		{ID: "retained", UserID: "alice", Title: "History", Status: sessionstate.Closed, WorkspaceDeleted: true},
		{ID: "other", UserID: "bob", Title: "Other", Status: sessionstate.Running},
		{ID: "internal", Status: sessionstate.Closed},
	}
	if err := db.Create(&seed).Error; err != nil {
		t.Fatal(err)
	}
	if _, err := records.Require("internal", ""); err != nil {
		t.Fatal(err)
	}
	if err := records.UpdatePresentation(t.Context(), "retained", "alice", api.SessionPatch{Title: new("changed")}); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		owner string
		want  [][2]string
	}{
		{"alice", [][2]string{{"current", "Live"}, {"retained", "History"}}},
		{"bob", [][2]string{{"other", "Other"}}},
		{"", nil},
	} {
		var rows []map[string]any
		scope := records.ArtifactSessions(t.Context(), tc.owner)
		if err := db.Raw("SELECT * FROM ? AS visible ORDER BY id", scope).Scan(&rows).Error; err != nil {
			t.Fatal(err)
		}
		if len(rows) != len(tc.want) {
			t.Fatalf("artifact sessions for %q: %v", tc.owner, rows)
		}
		for i, row := range rows {
			if len(row) != 2 || row["id"] != tc.want[i][0] || row["title"] != tc.want[i][1] {
				t.Fatalf("artifact session fields for %q: %v", tc.owner, row)
			}
		}
	}
}

func TestOwnedSessionReferencesAndChanges(t *testing.T) {
	records := projectRecords(t)
	ctx := t.Context()
	if _, err := records.ReadReferenceTarget(ctx, "u", "other"); !errors.Is(err, api.ErrReferenceTargetNotFound) {
		t.Fatalf("other owner's reference target: %v", err)
	}
	candidates, err := store.NewReferenceIndex(records).ReferenceCandidates(t.Context(), "u", "a", "", 1)
	if err != nil || len(candidates) != 3 {
		t.Fatalf("candidates: %v %v", candidates, err)
	}
	var ids []string
	for _, row := range candidates {
		ids = append(ids, row.ID)
	}
	slices.Sort(ids)
	if !slices.Equal(ids, []string{"b", "c", "unrelated"}) {
		t.Fatalf("unexpected candidates %v", ids)
	}
	workspace, err := records.WorkspaceSessions(ctx, "u", "project", []string{"parent", "foreign"})
	if err != nil || len(workspace) != 2 || workspace[0].ID != "a" || workspace[1].ID != "b" {
		t.Fatalf("workspace sessions: %v %v", workspace, err)
	}
	if err := records.UpdatePresentation(ctx, "other", "u", api.SessionPatch{Title: new("renamed")}); err != nil {
		t.Fatal(err)
	}
	chat, err := records.ChatBinding(ctx, "other")
	if err != nil {
		t.Fatal(err)
	}
	chat.UserID = "u"
	if err := records.SaveArtifactPin(ctx, chat, attachments.FileRef{ID: "preview"}); err == nil {
		t.Fatal("preview accepted the wrong session owner")
	}
	row, err := records.Require("other", "v")
	if err != nil || row.Title != "" || row.PreviewArtifact != nil {
		t.Fatalf("other session changed: %+v %v", row, err)
	}
}

func TestOwnerFilterPrecedesHistoryLimit(t *testing.T) {
	db := databasetest.TemporarySQLite(t)
	records := store.NewRecords(db)
	now := time.Now()
	rows := []conversationschema.Conversation{
		{ID: "mine", UserID: "alice", Status: sessionstate.Closed, UpdatedAt: now.Add(-time.Hour)},
	}
	// A full page of newer sessions from another owner must not hide mine.
	for i := range 200 {
		rows = append(rows, conversationschema.Conversation{
			ID: fmt.Sprintf("other-%03d", i), UserID: "bob", Status: sessionstate.Closed, UpdatedAt: now,
		})
	}
	if err := db.CreateInBatches(&rows, 20).Error; err != nil {
		t.Fatal(err)
	}
	mine, err := records.ListOwned("alice", false)
	if err != nil || len(mine) != 1 || mine[0].ID != "mine" {
		t.Fatalf("listed %d sessions, err=%v", len(mine), err)
	}
}
