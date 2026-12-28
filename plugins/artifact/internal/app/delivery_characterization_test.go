package app

import (
	"context"
	"errors"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/logger"

	"github.com/cocofhu/grasp/internal/databasetest"
	"github.com/cocofhu/grasp/plugins/artifact/internal/delivery"
	artifactschema "github.com/cocofhu/grasp/plugins/artifact/schema"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/attachments"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/message"
	conversationrecords "github.com/cocofhu/grasp/plugins/conversation/records/api/storage"
	conversationschema "github.com/cocofhu/grasp/plugins/conversation/records/schema"
	"github.com/cocofhu/grasp/plugins/storage/database"
	config "github.com/cocofhu/grasp/plugins/storage/settings"
)

const (
	deliverySessionID = "conversation-session"
	deliveryAsset     = "delivery-artifact"

	insertReceipt = "INSERT INTO artifact_deliveries"
	selectReceipt = "SELECT * FROM artifact_deliveries"

	selectReply = "SELECT * FROM conversation_messages"
	updateReply = "UPDATE conversation_messages"
	insertReply = "INSERT INTO conversation_messages"
)

func TestArtifactDeliveryPersistence(t *testing.T) {
	for _, fixture := range []struct {
		driver config.DatabaseDriver
		dsn    func(*testing.T) string
	}{
		{databasetest.SQLiteDriver, nil},
		{config.DatabaseDriverMySQL, databasetest.MySQLDSN},
		{config.DatabaseDriverPostgres, databasetest.PostgresDSN},
	} {
		t.Run(string(fixture.driver), func(t *testing.T) {
			root := t.TempDir()
			cfg := databasetest.Config(fixture.driver, filepath.Join(root, "delivery.db"))
			if fixture.dsn != nil {
				cfg.DSN = fixture.dsn(t)
			}
			db, err := databasetest.OpenWithFiles(cfg, filepath.Join(root, "payloads"))
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() {
				if err := database.Close(db); err != nil {
					t.Error(err)
				}
			})
			f := newDeliveryFixture(t, db)

			f.checkConversationDelivery()
		})
	}
}

type deliveryTrace struct {
	logger.Interface
	request    context.Context
	t          *testing.T
	statements []string
}

type deliveryRequestKey struct{}

func (l *deliveryTrace) Trace(ctx context.Context, _ time.Time, render func() (string, int64), _ error) {
	if l.statements == nil {
		return
	}
	if got := ctx.Value(deliveryRequestKey{}); got != l.request.Value(deliveryRequestKey{}) {
		l.t.Errorf("delivery SQL lost its request context: %v", got)
	}
	statement, _ := render()
	l.statements = append(l.statements, statement)
}

type deliveryFixture struct {
	t            *testing.T
	db           *gorm.DB
	trace        *deliveryTrace
	service      *ArtifactDeliveryService
	turn         attachments.Turn
	attachment   attachments.ArtifactAttachment
	publications int
}

// Delivery tests also save independent file namespaces without a persisted session.
func deliveryArtifacts(db *gorm.DB) *ArtifactService {
	return NewArtifactService(db, 0, func(context.Context, string) error { return nil }, conversationrecords.NewRecords(db).ArtifactSessions, conversationrecords.NewRecords(db))
}

func newDeliveryFixture(t *testing.T, db *gorm.DB) *deliveryFixture {
	t.Helper()
	if err := db.Create(&conversationschema.Conversation{ID: deliverySessionID}).Error; err != nil {
		t.Fatal(err)
	}
	ctx := context.WithValue(t.Context(), deliveryRequestKey{}, "request")
	trace := &deliveryTrace{Interface: logger.Discard, request: ctx, t: t}
	stored := db.WithContext(context.WithValue(t.Context(), deliveryRequestKey{}, "stored")).Session(&gorm.Session{Logger: trace})
	f := &deliveryFixture{t: t, db: db, trace: trace, service: deliveryArtifacts(stored).NewDelivery(attachments.DeliveryOptions{Replies: conversationrecords.NewFileDeliveryReplies(stored)}, delivery.Commit),
		attachment: attachments.ArtifactAttachment{ArtifactID: deliveryAsset, Revision: 2, Name: "report.pdf", Kind: attachments.ArtifactKindPDF, MimeType: "application/pdf", SizeBytes: 42},
	}
	f.service.CurrentTurn = func(context.Context, string) (attachments.Turn, error) { return f.turn, nil }
	f.service.NotifySession = func(sessionID string) {
		f.publications++
		if sessionID != f.turn.SessionID {
			t.Errorf("notified %q, want %q", sessionID, f.turn.SessionID)
		}
		// The normal database handle must see the receipt and the exact
		// delivered revision before observers are woken.
		f.assertReceipts(db, f.turn.TurnID, 1)
		var reply conversationschema.ConversationMessage
		if err := db.Where("session_id = ? AND turn_id = ?", sessionID, f.turn.TurnID).Take(&reply).Error; err != nil || !slices.Contains(reply.Files, f.withCaption("original")) {
			t.Errorf("published files %+v: %v", reply.Files, err)
		}
	}
	return f
}

func (f *deliveryFixture) withCaption(caption string) attachments.ArtifactAttachment {
	attachment := f.attachment
	attachment.Caption = caption
	attachment.DeliveryID = operationKey(f.turn, "send")
	return attachment
}

func (f *deliveryFixture) send(label, caption string, wantErr error, wantPublication bool, statements ...string) {
	f.t.Helper()
	f.trace.statements = []string{}
	before := f.publications
	got, err := f.service.deliver(f.trace.request, f.turn, "send", f.attachment, caption)
	statements = append([]string{"SELECT id FROM conversations", "SELECT artifact_id,revision FROM artifact_registrations"}, statements...)
	if wantPublication {
		statements = append(statements, "UPDATE conversations")
	}
	captured := f.trace.statements
	f.trace.statements = nil
	want := f.withCaption("original")
	if wantErr != nil {
		want.DeliveryID = ""
	}
	if !errors.Is(err, wantErr) || got != want {
		f.t.Errorf("%s returned (%+v, %v), want the original attachment and error %v", label, got, err, wantErr)
	}
	if wantPublication {
		before++
	}
	if f.publications != before {
		f.t.Errorf("%s publication count = %d, want %d", label, f.publications, before)
	}
	if len(captured) != len(statements) {
		f.t.Fatalf("%s statements = %v, want %v", label, captured, statements)
	}
	unquote := strings.NewReplacer("`", "", `"`, "")
	for i, query := range captured {
		f.t.Logf("SQL %s %02d %s", label, i+1, query)
		if !strings.HasPrefix(unquote.Replace(query), statements[i]) {
			f.t.Errorf("%s query %d = %q, want prefix %q", label, i+1, query, statements[i])
		}
	}
}

func (f *deliveryFixture) assertReceipts(db *gorm.DB, turnID string, want int64) {
	f.t.Helper()
	var n int64
	err := db.Model(&artifactschema.ArtifactDelivery{}).Where("turn_id = ?", turnID).Count(&n).Error
	if err != nil || n != want {
		f.t.Errorf("turn %q receipt count = %d, want %d (error %v)", turnID, n, want, err)
	}
}

func (f *deliveryFixture) checkConversationDelivery() {
	f.t.Helper()
	oldFile := attachments.ArtifactAttachment{ArtifactID: "old-artifact", Revision: 1, Name: "old.txt", Kind: attachments.ArtifactKindText}
	old := conversationschema.ConversationMessage{ID: "reply:conversation-existing", SessionID: "conversation-session", TurnID: "conversation-existing", ContextID: "old-context",
		Role: message.ConversationMessageRoleAssistant, Content: "existing reply", Files: []attachments.ArtifactAttachment{oldFile}}
	if err := f.db.Create(&old).Error; err != nil {
		f.t.Fatal(err)
	}
	failure := errors.New("last Conversation reply write failed")
	rejectCreate, rejectUpdate := true, false
	reject := func(tx *gorm.DB) {
		if tx.Statement.Table == "conversation_messages" {
			f.assertReceipts(tx.Session(&gorm.Session{NewDB: true, Logger: logger.Discard}), f.turn.TurnID, 1)
			_ = tx.AddError(failure)
		}
	}
	if err := f.db.Callback().Create().Before("gorm:create").Register("test:reject_delivery_reply_insert", func(tx *gorm.DB) {
		if rejectCreate {
			reject(tx)
		}
	}); err != nil {
		f.t.Fatal(err)
	}
	if err := f.db.Callback().Update().Before("gorm:update").Register("test:reject_delivery_reply_update", func(tx *gorm.DB) {
		if rejectUpdate {
			reject(tx)
		}
	}); err != nil {
		f.t.Fatal(err)
	}
	f.turn = attachments.Turn{SessionID: old.SessionID, TurnID: "conversation-new", ContextID: "new-context"}
	f.send("conversation-new-rollback", "original", failure, false, insertReceipt, selectReply)
	f.assertReceipts(f.db, f.turn.TurnID, 0)
	var reply conversationschema.ConversationMessage
	if err := f.db.First(&reply, "id = ?", "reply:"+f.turn.TurnID).Error; !errors.Is(err, gorm.ErrRecordNotFound) {
		f.t.Fatalf("new reply after rollback: %+v, %v", reply, err)
	}
	rejectCreate = false
	f.send("conversation-new-commit", "original", nil, true, insertReceipt, selectReply, insertReply)
	f.send("conversation-duplicate", "another caption", nil, false, insertReceipt, selectReceipt)
	f.assertReceipts(f.db, f.turn.TurnID, 1)
	f.assertReply("reply:"+f.turn.TurnID, f.turn.ContextID, "", f.withCaption("original"))

	f.turn = attachments.Turn{SessionID: old.SessionID, TurnID: old.TurnID, ContextID: old.ContextID}
	rejectUpdate = true
	f.send("conversation-existing-rollback", "original", failure, false, insertReceipt, selectReply)
	f.assertReceipts(f.db, f.turn.TurnID, 0)
	f.assertReply(old.ID, old.ContextID, old.Content, oldFile)
	rejectUpdate = false
	f.send("conversation-existing-commit", "original", nil, true, insertReceipt, selectReply, updateReply)
	f.assertReply(old.ID, old.ContextID, old.Content, oldFile, f.withCaption("original"))
}

func (f *deliveryFixture) assertReply(id, contextID, content string, files ...attachments.ArtifactAttachment) {
	f.t.Helper()
	var row conversationschema.ConversationMessage
	if err := f.db.First(&row, "id = ?", id).Error; err != nil {
		f.t.Fatal(err)
	}
	if row.SessionID != f.turn.SessionID || row.TurnID != f.turn.TurnID || row.Role != message.ConversationMessageRoleAssistant ||
		row.ContextID != contextID || row.Content != content || !slices.Equal(row.Files, files) {
		f.t.Errorf("reply %q = %+v, want the saved context %q, content %q, files %v", id, row, contextID, content, files)
	}
}
