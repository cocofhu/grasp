package app

import (
	"context"
	"errors"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/cocofhu/grasp/internal/config"
	"github.com/cocofhu/grasp/internal/database"
	"github.com/cocofhu/grasp/internal/databasetest"
	"github.com/cocofhu/grasp/internal/models"
	"github.com/cocofhu/grasp/internal/sandboxops"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

const (
	deliveryRunID  = "delivery-run"
	deliveryNodeID = "delivery-node"
	deliveryAsset  = "delivery-artifact"

	insertReceipt = "INSERT INTO artifact_deliveries"
	selectReceipt = "SELECT * FROM artifact_deliveries"
	updateState   = "UPDATE state_runs"
	updateChat    = "UPDATE react_conversations"
	selectReply   = "SELECT * FROM solo_messages"
	updateReply   = "UPDATE solo_messages"
	insertReply   = "INSERT INTO solo_messages"
)

func TestArtifactDeliveryPersistence(t *testing.T) {
	for _, fixture := range []struct {
		driver config.DatabaseDriver
		dsn    func(*testing.T) string
	}{
		{config.DatabaseDriverSQLite, nil},
		{config.DatabaseDriverMySQL, databasetest.MySQLDSN},
		{config.DatabaseDriverPostgres, databasetest.PostgresDSN},
	} {
		t.Run(string(fixture.driver), func(t *testing.T) {
			root := t.TempDir()
			cfg := config.DatabaseConfig{Driver: fixture.driver, Path: filepath.Join(root, "delivery.db")}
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
			f.checkRunDelivery()
			f.checkSoloDelivery()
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
	turn         ArtifactTurn
	attachment   models.ArtifactAttachment
	publications int
}

func newDeliveryFixture(t *testing.T, db *gorm.DB) *deliveryFixture {
	t.Helper()
	ctx := context.WithValue(t.Context(), deliveryRequestKey{}, "request")
	trace := &deliveryTrace{Interface: logger.Discard, request: ctx, t: t}
	stored := db.WithContext(context.WithValue(t.Context(), deliveryRequestKey{}, "stored")).Session(&gorm.Session{Logger: trace})
	f := &deliveryFixture{t: t, db: db, trace: trace, service: NewFileDeliveryService(stored, nil, nil, sandboxops.NewFileDelivery(stored)),
		attachment: models.ArtifactAttachment{ArtifactID: deliveryAsset, Revision: 2, Name: "report.pdf", Kind: models.ArtifactKindPDF, MimeType: "application/pdf", SizeBytes: 42},
	}
	f.service.CurrentTurn = func(string, string) (ArtifactTurn, error) { return f.turn, nil }
	f.service.Published = func(runID, nodeID string, turn ArtifactTurn, attachment models.ArtifactAttachment) {
		f.publications++
		if runID != deliveryRunID || nodeID != deliveryNodeID || turn != f.turn || attachment != f.withCaption("original") {
			t.Errorf("published (%q, %q, %+v, %+v)", runID, nodeID, turn, attachment)
		}
		// The normal database handle must see the receipt during publication.
		f.assertReceipts(db, turn.TurnID, 1)
	}
	return f
}

func (f *deliveryFixture) withCaption(caption string) models.ArtifactAttachment {
	attachment := f.attachment
	attachment.Caption = caption
	return attachment
}

func (f *deliveryFixture) send(label, caption string, wantErr error, wantPublication bool, statements ...string) {
	f.t.Helper()
	f.trace.statements = []string{}
	before := f.publications
	got, err := f.service.deliver(f.trace.request, deliveryRunID, deliveryNodeID, f.turn, f.attachment, caption)
	captured := f.trace.statements
	f.trace.statements = nil
	if !errors.Is(err, wantErr) || got != f.withCaption("original") {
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
	err := db.Model(&models.ArtifactDelivery{}).Where("turn_id = ?", turnID).Count(&n).Error
	if err != nil || n != want {
		f.t.Errorf("turn %q receipt count = %d, want %d (error %v)", turnID, n, want, err)
	}
}

func (f *deliveryFixture) checkRunDelivery() {
	f.t.Helper()
	state := models.StateRun{ID: 7, RunID: deliveryRunID, NodeID: deliveryNodeID, Iteration: 2, Status: models.NodeRunStatusCompleted}
	chat := models.ReactConversation{ID: 8, RunID: deliveryRunID, NodeID: deliveryNodeID, Iteration: state.Iteration}
	other := models.ReactConversation{ID: 9, RunID: deliveryRunID, NodeID: deliveryNodeID, Iteration: state.Iteration + 1}
	for _, row := range []any{&state, &chat, &other} {
		if err := f.db.Create(row).Error; err != nil {
			f.t.Fatal(err)
		}
	}
	for _, table := range []string{"state_runs", "react_conversations"} {
		if err := f.db.Table(table).Where("run_id = ?", deliveryRunID).UpdateColumn("has_file_deliveries", false).Error; err != nil {
			f.t.Fatal(err)
		}
	}
	f.turn = ArtifactTurn{TurnID: "run-turn", StateRunID: state.ID, Iteration: state.Iteration}
	failure := errors.New("last Run conversation write failed")
	reject := true
	if err := f.db.Callback().Update().Before("gorm:update").Register("test:reject_delivery_conversation", func(tx *gorm.DB) {
		if reject && tx.Statement.Table == "react_conversations" {
			read := tx.Session(&gorm.Session{NewDB: true, Logger: logger.Discard})
			f.assertReceipts(read, f.turn.TurnID, 1)
			f.assertDeliveryFlag(read, "state_runs", state.ID, true)
			_ = tx.AddError(failure)
		}
	}); err != nil {
		f.t.Fatal(err)
	}
	f.send("run-rollback", " original ", failure, false, insertReceipt, updateState)
	f.assertReceipts(f.db, f.turn.TurnID, 0)
	f.assertDeliveryFlag(f.db, "state_runs", state.ID, false)
	f.assertDeliveryFlag(f.db, "react_conversations", chat.ID, false)
	reject = false
	f.send("run-commit", " original ", nil, true, insertReceipt, updateState, updateChat)
	f.send("run-duplicate", "different caption", nil, false, insertReceipt, selectReceipt)
	f.assertReceipts(f.db, f.turn.TurnID, 1)
	f.assertDeliveryFlag(f.db, "state_runs", state.ID, true)
	f.assertDeliveryFlag(f.db, "react_conversations", chat.ID, true)
	f.assertDeliveryFlag(f.db, "react_conversations", other.ID, false)
	f.turn = ArtifactTurn{TurnID: "run-without-state", Iteration: chat.Iteration}
	f.send("run-without-state", "original", nil, true, insertReceipt, updateChat)
}

func (f *deliveryFixture) assertDeliveryFlag(db *gorm.DB, table string, id uint, want bool) {
	f.t.Helper()
	var got bool
	err := db.Table(table).Select("has_file_deliveries").Where("id = ?", id).Row().Scan(&got)
	if err != nil || got != want {
		f.t.Errorf("%s %d file delivery flag = %t, want %t (error %v)", table, id, got, want, err)
	}
}

func (f *deliveryFixture) checkSoloDelivery() {
	f.t.Helper()
	oldFile := models.ArtifactAttachment{ArtifactID: "old-artifact", Revision: 1, Name: "old.txt", Kind: models.ArtifactKindText}
	old := models.SoloMessage{ID: "reply:solo-existing", SessionID: "solo-session", TurnID: "solo-existing", ContextID: "old-context",
		Role: models.SoloMessageRoleAssistant, Content: "existing reply", Files: []models.ArtifactAttachment{oldFile}}
	if err := f.db.Create(&old).Error; err != nil {
		f.t.Fatal(err)
	}
	failure := errors.New("last Solo reply write failed")
	rejectCreate, rejectUpdate := true, false
	reject := func(tx *gorm.DB) {
		if tx.Statement.Table == "solo_messages" {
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
	f.turn = ArtifactTurn{SessionID: old.SessionID, TurnID: "solo-new", ContextID: "new-context"}
	f.send("solo-new-rollback", "original", failure, false, insertReceipt, selectReply, updateReply)
	f.assertReceipts(f.db, f.turn.TurnID, 0)
	var reply models.SoloMessage
	if err := f.db.First(&reply, "id = ?", "reply:"+f.turn.TurnID).Error; !errors.Is(err, gorm.ErrRecordNotFound) {
		f.t.Fatalf("new reply after rollback: %+v, %v", reply, err)
	}
	rejectCreate = false
	f.send("solo-new-commit", "original", nil, true, insertReceipt, selectReply, updateReply, insertReply)
	f.send("solo-duplicate", "another caption", nil, false, insertReceipt, selectReceipt)
	f.assertReceipts(f.db, f.turn.TurnID, 1)
	f.assertReply("reply:"+f.turn.TurnID, f.turn.ContextID, "", f.withCaption("original"))

	f.turn = ArtifactTurn{SessionID: old.SessionID, TurnID: old.TurnID, ContextID: "new-context"}
	rejectUpdate = true
	f.send("solo-existing-rollback", "original", failure, false, insertReceipt, selectReply)
	f.assertReceipts(f.db, f.turn.TurnID, 0)
	f.assertReply(old.ID, old.ContextID, old.Content, oldFile)
	rejectUpdate = false
	f.send("solo-existing-commit", "original", nil, true, insertReceipt, selectReply, updateReply)
	f.assertReply(old.ID, old.ContextID, old.Content, oldFile, f.withCaption("original"))
}

func (f *deliveryFixture) assertReply(id, contextID, content string, files ...models.ArtifactAttachment) {
	f.t.Helper()
	var row models.SoloMessage
	if err := f.db.First(&row, "id = ?", id).Error; err != nil {
		f.t.Fatal(err)
	}
	if row.SessionID != f.turn.SessionID || row.TurnID != f.turn.TurnID || row.Role != models.SoloMessageRoleAssistant ||
		row.ContextID != contextID || row.Content != content || !slices.Equal(row.Files, files) {
		f.t.Errorf("reply %q = %+v, want the saved context %q, content %q, files %v", id, row, contextID, content, files)
	}
}
