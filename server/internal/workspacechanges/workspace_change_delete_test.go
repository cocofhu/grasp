package workspacechanges_test

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/cocofhu/grasp/internal/databasetest"

	"github.com/cocofhu/grasp/internal/lifecycle"

	"github.com/cocofhu/grasp/internal/models"
	solosession "github.com/cocofhu/grasp/internal/soloflow/session"
	"github.com/google/uuid"
	"gorm.io/gorm"
)

func TestWorkspaceChangeOwnerDeletionIsAtomic(t *testing.T) {
	const ownerID, user = "shared-owner-id", "alice"
	owners := []workspaceDeletionOwner{
		{"run", "runs", "run_variables", "run_id", func(_ context.Context, db *gorm.DB) error {
			return lifecycle.NewRunService(db).Delete(ownerID)
		}},
		{"solo", "solo_sessions", "solo_messages", "session_id", func(ctx context.Context, db *gorm.DB) error {
			return solosession.NewSoloService(db, nil, nil, nil).Delete(ctx, ownerID, user)
		}},
	}

	for _, target := range owners {
		t.Run(target.kind, func(t *testing.T) {
			checkWorkspaceChangeOwnerDeletion(t, target, owners, ownerID, user)
		})
	}
}

func checkWorkspaceChangeOwnerDeletion(t *testing.T, target workspaceDeletionOwner, owners []workspaceDeletionOwner, ownerID, user string) {
	db := databasetest.TemporarySQLite(t)
	// Use the same ID for both kinds so a missing owner-kind filter is visible.
	for _, row := range []any{
		&models.Run{ID: ownerID, Status: models.RunStatusCompleted},
		&models.RunVariable{RunID: ownerID, Name: "variable"},
		&models.SoloSession{ID: ownerID, UserID: user, Status: models.SoloStatusClosed},
		&models.SoloMessage{ID: "message", SessionID: ownerID, Role: models.SoloMessageRoleUser},
	} {
		if err := db.Create(row).Error; err != nil {
			t.Fatal(err)
		}
	}

	byKind := make(map[string]workspaceDeletionArchives)
	for _, owner := range owners {
		ids := workspaceDeletionArchives{baseline: uuid.NewString(), snapshot: uuid.NewString()}
		byKind[owner.kind] = ids
		for _, row := range []struct {
			table  string
			values map[string]any
		}{
			{"workspace_change_baselines", map[string]any{"owner_kind": owner.kind, "owner_id": ownerID, "generation": 1, "archive_id": ids.baseline}},
			{"workspace_change_snapshots", map[string]any{"owner_kind": owner.kind, "owner_id": ownerID, "generation": 1, "id": ids.snapshot}},
			{"workspace_change_contents", map[string]any{"snapshot_id": ids.snapshot, "file_id": "file"}},
		} {
			if err := db.Table(row.table).Create(row.values).Error; err != nil {
				t.Fatal(err)
			}
		}
	}

	ids := byKind[target.kind]
	// Reject the final owner DELETE only once both archives are queued.
	// That proves the test reaches the last step after workspace cleanup.
	trigger := fmt.Sprintf(`CREATE TRIGGER reject_workspace_owner_delete
BEFORE DELETE ON %s
WHEN (SELECT COUNT(*) FROM workspace_change_garbages WHERE id IN ('%s', '%s')) = 2
BEGIN
	SELECT RAISE(ABORT, 'forced workspace owner delete failure');
END`, target.table, ids.baseline, ids.snapshot)
	if err := db.Exec(trigger).Error; err != nil {
		t.Fatal(err)
	}
	if err := target.remove(t.Context(), db); err == nil || !strings.Contains(err.Error(), "forced workspace owner delete failure") {
		t.Fatalf("expected final owner delete to reject the transaction, got %v", err)
	}
	assertWorkspaceDeletionCounts(t, db, owners, byKind, target.kind, false, ownerID)

	if err := db.Exec("DROP TRIGGER reject_workspace_owner_delete").Error; err != nil {
		t.Fatal(err)
	}
	if err := target.remove(t.Context(), db); err != nil {
		t.Fatal(err)
	}
	assertWorkspaceDeletionCounts(t, db, owners, byKind, target.kind, true, ownerID)
}

type workspaceDeletionOwner struct {
	kind, table, childTable, childKey string
	remove                            func(context.Context, *gorm.DB) error
}

type workspaceDeletionArchives struct{ baseline, snapshot string }

func assertWorkspaceDeletionCounts(t *testing.T, db *gorm.DB, owners []workspaceDeletionOwner, byKind map[string]workspaceDeletionArchives, removedKind string, deleted bool, ownerID string) {
	t.Helper()
	for _, owner := range owners {
		ids := byKind[owner.kind]
		present, queued := int64(1), int64(0)
		if deleted && owner.kind == removedKind {
			present, queued = 0, 2
		}
		for _, check := range []struct {
			table, where string
			args         []any
			want         int64
		}{
			{owner.table, "id = ?", []any{ownerID}, present},
			{owner.childTable, owner.childKey + " = ?", []any{ownerID}, present},
			{"workspace_change_baselines", "archive_id = ?", []any{ids.baseline}, present},
			{"workspace_change_snapshots", "id = ?", []any{ids.snapshot}, present},
			{"workspace_change_contents", "snapshot_id = ?", []any{ids.snapshot}, present},
			{"workspace_change_garbages", "id IN ?", []any{[]string{ids.baseline, ids.snapshot}}, queued},
		} {
			var got int64
			if err := db.Table(check.table).Where(check.where, check.args...).Count(&got).Error; err != nil || got != check.want {
				t.Errorf("%s %s count = %d, want %d (%v)", owner.kind, check.table, got, check.want, err)
			}
		}
	}
}
