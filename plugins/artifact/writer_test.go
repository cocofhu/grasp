package artifact_test

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"

	"gorm.io/gorm"

	"github.com/cocofhu/grasp/internal/databasetest"
	apperr "github.com/cocofhu/grasp/kernel/errors"
	"github.com/cocofhu/grasp/kernel/registry"
	"github.com/cocofhu/grasp/plugins/artifact"
	artifactapi "github.com/cocofhu/grasp/plugins/artifact/api"
	artifactcodes "github.com/cocofhu/grasp/plugins/artifact/api/errcodes"
	"github.com/cocofhu/grasp/plugins/artifact/artifacttest"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/attachments"
	conversation "github.com/cocofhu/grasp/plugins/conversation/records/api/storage"
	conversationschema "github.com/cocofhu/grasp/plugins/conversation/records/schema"
	"github.com/cocofhu/grasp/plugins/storage/database"
	config "github.com/cocofhu/grasp/plugins/storage/settings"
)

type editProject struct {
	artifacttest.Project
	revoked atomic.Bool
	events  atomic.Int32
}

func (p *editProject) ArtifactWriteScope(ctx context.Context, id, actor string) (attachments.Turn, error) {
	if id != "left" || actor != "" && actor != "alice" || database.InTransaction(ctx) && p.revoked.Load() {
		return attachments.Turn{}, context.Canceled
	}
	scope := attachments.Turn{SessionID: id, ChatID: "chat"}
	if actor == "" {
		scope.TurnID = "turn"
	}
	return scope, nil
}

func (p *editProject) CurrentConversationTurn(context.Context, string) (attachments.Turn, error) {
	return attachments.Turn{SessionID: "left", ChatID: "chat", TurnID: "turn"}, nil
}

func (p *editProject) ArtifactChanged(string, string, int) { p.events.Add(1) }

func editor(t *testing.T, db *gorm.DB) (artifact.Outputs, *editProject) {
	t.Helper()
	if err := db.Create(&conversationschema.Conversation{ID: "left", UserID: "alice"}).Error; err != nil {
		t.Fatal(err)
	}
	sessions := conversation.NewRecords(db)
	p := &editProject{}
	out, err := artifact.Register(registry.Env{}, artifact.Inputs{
		DB: db, Project: p, Replies: conversation.NewFileDeliveryReplies(db), MaxFileBytes: 512,
		ArtifactSessions: sessions.ArtifactSessions, LockSession: sessions.LockSession, ArtifactPins: sessions,
	})
	if err != nil {
		t.Fatal(err)
	}
	return out, p
}

func change(id string, rev int, body string) artifactapi.Change {
	return artifactapi.Change{ArtifactID: id, BaseRevision: &rev, Name: "board.json", Body: strings.NewReader(body)}
}

func TestWriterRequiresBaseAndRechecksAccess(t *testing.T) {
	db := databasetest.TemporarySQLite(t)
	out, p := editor(t, db)
	ctx := t.Context()
	for _, actor := range []string{"", "mallory"} {
		if _, err := out.Writer.Write(ctx, "left", actor, change("", 0, "body")); err == nil {
			t.Fatal("invalid actor accepted")
		}
	}
	noBase := change("", 0, "body")
	noBase.BaseRevision = nil
	for _, in := range []artifactapi.Change{noBase, change("id", 0, "body"), change("", 1, "body"), change("id", -1, "body"), change("", 0, strings.Repeat("a", 513))} {
		if _, err := out.Writer.Write(ctx, "left", "alice", in); err == nil {
			t.Fatal("invalid write accepted")
		}
	}
	if _, err := out.Writer.Write(database.WithTx(ctx, db), "left", "alice", change("", 0, "body")); err == nil {
		t.Fatal("accepted externally owned transaction")
	}
	p.revoked.Store(true)
	if _, err := out.Writer.Write(ctx, "left", "alice", change("", 0, "body")); !errors.Is(err, context.Canceled) {
		t.Fatalf("project permission not rechecked: %v", err)
	}
	if rows, err := out.Service.BySession(ctx, "left"); err != nil || len(rows) != 0 || p.events.Load() != 0 {
		t.Fatalf("rejected write visible: %v %v", rows, err)
	}
}

func requireConflict(t *testing.T, err error) {
	t.Helper()
	var apiErr *apperr.Error
	if !errors.As(err, &apiErr) || apiErr.Status != http.StatusConflict || apiErr.Code != artifactcodes.ArtifactRevisionConflict {
		t.Fatalf("wanted revision conflict, got %v", err)
	}
}

func TestBrowserAndTurnWritersShareRevisionLock(t *testing.T) {
	withArtifactDatabases(t, func(t *testing.T, _ config.DatabaseDriver, db *gorm.DB, _ *fileSaveTrace) {
		out, p := editor(t, db)
		ctx := t.Context()
		first, err := out.Writer.WriteTurn(ctx, "left", change("", 0, "first"))
		if err != nil || first.Revision != 1 || first.ArtifactID == "" {
			t.Fatal(first, err)
		}
		id := first.ArtifactID
		result := make(chan error, 2)
		go func() {
			_, err := out.Writer.Write(ctx, "left", "alice", change(id, 1, "browser"))
			result <- err
		}()
		go func() {
			_, err := out.Writer.WriteTurn(ctx, "left", change(id, 1, "agent"))
			result <- err
		}()
		a, b := <-result, <-result
		if a != nil {
			a, b = b, a
		}
		if a != nil {
			t.Fatalf("both writers failed: %v, %v", a, b)
		}
		requireConflict(t, b)
		if v, ok, err := out.Service.GetVersion(ctx, id, 1); err != nil || !ok || v.Revision != 1 {
			t.Fatal(v, ok, err)
		}
		for _, in := range []artifactapi.Change{change("", 0, "new"), change(id, 1, "agent"), change("deleted-id", 2, "browser")} {
			_, err := out.Writer.Write(ctx, "left", "alice", in)
			requireConflict(t, err)
		}
		last, err := out.Writer.Write(ctx, "left", "alice", change(id, 2, "final"))
		if err != nil || last.Revision != 3 || last.ArtifactID != id {
			t.Fatal(last, err)
		}
		_, err = out.Writer.WriteTurn(ctx, "left", change(id, 2, "stale"))
		requireConflict(t, err)
		same, err := out.Writer.Write(ctx, "left", "alice", change(id, 3, "final"))
		if err != nil || same.Revision != 3 || p.events.Load() != 3 {
			t.Fatalf("duplicate update: %v, events=%d, err=%v", same, p.events.Load(), err)
		}
	})
}

func TestWriterDoesNotRecreateDeletedHead(t *testing.T) {
	out, p := editor(t, databasetest.TemporarySQLite(t))
	ctx := t.Context()
	first, err := out.Writer.Write(ctx, "left", "alice", change("", 0, "one"))
	if err != nil {
		t.Fatal(err)
	}
	if err := out.Service.DeleteByID(ctx, first.ArtifactID); err != nil {
		t.Fatal(err)
	}
	_, err = out.Writer.Write(ctx, "left", "alice", change(first.ArtifactID, 1, "two"))
	requireConflict(t, err)
	_, err = out.Writer.Write(ctx, "left", "alice", change("", 0, "new"))
	if err != nil {
		t.Fatal(err)
	}
	_, err = out.Writer.Write(ctx, "left", "alice", change(first.ArtifactID, 1, "stale"))
	requireConflict(t, err)
	if p.events.Load() != 2 {
		t.Fatal("unexpected notification")
	}
}

func TestEditorProtectsExistingNameFromBlindRunnerUpload(t *testing.T) {
	out, _ := editor(t, databasetest.TemporarySQLite(t))
	out.RequireBase(".draw")
	ctx := t.Context()
	register := func(op, name, body string) (attachments.ArtifactAttachment, error) {
		return out.Delivery.Register(ctx, "left", manifest(name, op, body))
	}
	first, err := register("A", "scene.DRAW", "one")
	if err != nil {
		t.Fatal(err)
	}
	update := change(first.ArtifactID, 1, "browser")
	update.Name = first.Name
	if latest, err := out.Writer.Write(ctx, "left", "alice", update); err != nil || latest.Revision != 2 {
		t.Fatal(latest, err)
	}
	_, err = register("B", "scene.DRAW", "stale")
	requireConflict(t, err)
	if replay, err := register("A", "scene.DRAW", "one"); err != nil || replay != first {
		t.Fatal(replay, err)
	}
	if _, err := register("C", "other.json", "one"); err != nil {
		t.Fatal(err)
	}
	if next, err := register("D", "other.json", "two"); err != nil || next.Revision != 2 {
		t.Fatal(next, err)
	}
}
