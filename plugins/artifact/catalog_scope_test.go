package artifact_test

import (
	"context"
	"errors"
	"testing"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"github.com/cocofhu/grasp/internal/databasetest"
	"github.com/cocofhu/grasp/kernel/registry"
	"github.com/cocofhu/grasp/plugins/artifact"
	"github.com/cocofhu/grasp/plugins/artifact/artifacttest"
	artifactschema "github.com/cocofhu/grasp/plugins/artifact/schema"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/attachments"
	conversation "github.com/cocofhu/grasp/plugins/conversation/records/api/storage"
	conversationschema "github.com/cocofhu/grasp/plugins/conversation/records/schema"
	"github.com/cocofhu/grasp/plugins/storage/database"
	config "github.com/cocofhu/grasp/plugins/storage/settings"
)

// No conversation rows are present. Only the injected relation can provide
// visibility and the title for the catalog, ownership checks and reference picker.
func TestCatalogUsesInjectedSessionScope(t *testing.T) {
	db := databasetest.TemporarySQLite(t)
	ctx := t.Context()
	for _, id := range []string{"visible", "hidden"} {
		row := artifactschema.Artifact{ID: id, SessionID: id, Name: "file.txt"}
		if err := db.Create(&row).Error; err != nil {
			t.Fatal(err)
		}
	}
	sessions := conversation.NewRecords(db)
	out, err := registry.Register(registry.NewHost(), "artifact", artifact.Inputs{
		Project: artifacttest.Project{}, Replies: conversation.NewFileDeliveryReplies(db),
		DB: db, LockSession: sessions.LockSession, ArtifactPins: sessions,
		ArtifactSessions: func(request context.Context, owner string) clause.Expression {
			if request != ctx || owner != "alice" {
				t.Fatalf("catalog request lost its scope for %q", owner)
			}
			return gorm.Expr("(SELECT ? AS id, ? AS title)", "visible", "Scoped title")
		},
	}, artifact.Register)
	if err != nil {
		t.Fatal(err)
	}
	f := attachments.Filter{UserID: "alice", Q: "Scoped"}
	for _, list := range []func(context.Context, attachments.Filter, int, int) ([]attachments.Artifact, int64, error){out.Service.AllPage, out.Service.AllPageBySession} {
		rows, total, err := list(ctx, f, 1, 10)
		if err != nil || total != 1 || len(rows) != 1 || rows[0].ID != "visible" || rows[0].SessionTitle != "Scoped title" {
			t.Fatalf("page: %v total=%d err=%v", rows, total, err)
		}
	}
	for _, id := range []string{"visible", "hidden"} {
		ok, err := out.Service.Owned(ctx, id, "alice")
		if err != nil || ok != (id == "visible") {
			t.Fatalf("owned %s: %t %v", id, ok, err)
		}
	}
	page, err := out.References.SearchArtifactReferences(ctx, "alice", "", 1)
	if err != nil || page.Total != 1 || len(page.Items) != 1 || page.Items[0].ID != "visible" {
		t.Fatalf("references: %+v %v", page, err)
	}
	if _, err := out.References.ArtifactReferenceRecord(ctx, "alice", "hidden"); !errors.Is(err, attachments.ErrReferenceNotFound) {
		t.Fatalf("hidden reference: %v", err)
	}
}

func TestArtifactCatalogTransaction(t *testing.T) {
	withArtifactDatabases(t, func(t *testing.T, _ config.DatabaseDriver, db *gorm.DB, trace *fileSaveTrace) {
		sessions := conversation.NewRecords(db)
		module, err := artifact.New(artifact.Inputs{DB: db, LockSession: sessions.LockSession, ArtifactPins: sessions, ArtifactSessions: sessions.ArtifactSessions})
		if err != nil {
			t.Fatal(err)
		}
		service := module.API()
		filter := attachments.Filter{UserID: "alice"}
		rollback := errors.New("test rollback")
		err = db.Transaction(func(tx *gorm.DB) error {
			ctx := database.WithTx(t.Context(), tx)
			if err := tx.Create(&conversationschema.Conversation{ID: "retained", UserID: "alice", Title: "History", WorkspaceDeleted: true}).Error; err != nil {
				return err
			}
			if err := tx.Create(&artifactschema.Artifact{ID: "file", SessionID: "retained", Name: "notes.txt"}).Error; err != nil {
				return err
			}
			trace.statements = []string{}
			rows, total, err := service.AllPage(ctx, filter, 1, 5)
			if err != nil || total != 1 || len(rows) != 1 || rows[0].SessionTitle != "History" {
				t.Fatalf("transactional page: %v total=%d %v", rows, total, err)
			}
			if len(trace.statements) != 2 {
				t.Fatalf("expected count and page queries: %v", trace.statements)
			}
			trace.statements = nil
			return rollback
		})
		if !errors.Is(err, rollback) {
			t.Fatal(err)
		}
		if rows, total, err := service.AllPage(t.Context(), filter, 1, 5); err != nil || total != 0 || len(rows) != 0 {
			t.Fatalf("after rollback: %v total=%d %v", rows, total, err)
		}
	})
}
