package filestore_test

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"gorm.io/driver/sqlite"
	"gorm.io/gorm"

	"github.com/cocofhu/grasp/internal/databasetest"
	artifactschema "github.com/cocofhu/grasp/plugins/artifact/schema"
	turnqueueschema "github.com/cocofhu/grasp/plugins/conversation/queue/schema"
	auditschema "github.com/cocofhu/grasp/plugins/identity/audit/schema"
	"github.com/cocofhu/grasp/plugins/storage/filestore"
)

func TestBoundedImportDoesNotPublishOversizeOrFailedInput(t *testing.T) {
	root := t.TempDir()
	s, err := filestore.New(databasetest.Bucket(root))
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err = s.PutBounded(context.Background(), strings.NewReader("12345"), filestore.Binary, 4); err == nil {
		t.Fatal("oversize accepted")
	}
	files, err := filepath.Glob(filepath.Join(root, "sha256", "*", "*"))
	if err != nil || len(files) != 0 {
		t.Fatalf("published=%v err=%v", files, err)
	}
	files, _ = filepath.Glob(filepath.Join(root, "tmp", "*"))
	if len(files) != 0 {
		t.Fatalf("temporary files leaked: %v", files)
	}
	if _, _, err = s.PutBounded(context.Background(), strings.NewReader("x"), filestore.Text, 0); err == nil {
		t.Fatal("invalid limit accepted")
	}
}

func TestBinaryPendingPayloadAndInvalidStoredReferences(t *testing.T) {
	db := fileDB(t)
	if err := db.AutoMigrate(&turnqueueschema.ChatPendingTurn{}, &auditschema.AuditEvent{}); err != nil {
		t.Fatal(err)
	}
	payload := []byte{0, 255, 1, 9, 0}
	row := turnqueueschema.ChatPendingTurn{ID: "pending-file", Payload: payload}
	if err := db.Create(&row).Error; err != nil {
		t.Fatal(err)
	}
	var stored string
	if err := db.Table("chat_pending_turns").Select("payload").Where("id = ?", row.ID).Row().Scan(&stored); err != nil || !filestore.IsRef(stored) {
		t.Fatalf("SQL=%q err=%v", stored, err)
	}
	var got turnqueueschema.ChatPendingTurn
	if err := db.First(&got, "id = ?", row.ID).Error; err != nil || !bytes.Equal(got.Payload, payload) {
		t.Fatalf("payload=%v err=%v", got.Payload, err)
	}
	// A current database should contain file references or empty values.
	if err := db.Exec("UPDATE chat_pending_turns SET payload = ? WHERE id = ?", "inline", row.ID).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.First(&got, "id = ?", row.ID).Error; err == nil {
		t.Fatal("unexpected inline file payload accepted")
	}
}

func TestReferencesSurviveRestartAndCannotBeInjectedByImageInput(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "db.sqlite")
	root := filepath.Join(dir, "objects")
	open := func() *gorm.DB {
		db, err := gorm.Open(sqlite.Open(path), &gorm.Config{})
		if err != nil {
			t.Fatal(err)
		}
		if err = filestore.Attach(db, databasetest.Bucket(root)); err != nil {
			t.Fatal(err)
		}
		return db
	}
	db := open()
	if err := db.AutoMigrate(&artifactschema.Artifact{}); err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&artifactschema.Artifact{ID: "text", Kind: "text", Content: "retained bytes"}).Error; err != nil {
		t.Fatal(err)
	}
	var ref string
	if err := db.Table("artifacts").Select("content").Where("id = ?", "text").Row().Scan(&ref); err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&artifactschema.Artifact{ID: "injected", Kind: "image", Content: ref}).Error; err == nil {
		t.Fatal("untrusted image input selected a stored object")
	}
	sqlDB, _ := db.DB()
	_ = sqlDB.Close()
	db = open()
	t.Cleanup(func() { conn, _ := db.DB(); _ = conn.Close() })
	var got artifactschema.Artifact
	if err := db.First(&got, "id = ?", "text").Error; err != nil || got.Content != "retained bytes" {
		t.Fatalf("reopened=%+v err=%v", got, err)
	}
	s, _ := filestore.FromDB(db)
	f, err := s.Open(context.Background(), ref)
	if err != nil {
		t.Fatal(err)
	}
	name := sharedPayloadPath(t, root, ref)
	_ = f.Close()
	_ = os.Remove(name)
	if err := db.Take(&got, "id = ?", "text").Error; err == nil {
		t.Fatal("missing payload accepted")
	}
}

func TestPreparedBytesStayInTheirArchive(t *testing.T) {
	db := fileDB(t)
	if err := db.AutoMigrate(&turnqueueschema.ChatPendingTurn{}); err != nil {
		t.Fatal(err)
	}
	store, err := filestore.FromDB(db)
	if err != nil {
		t.Fatal(err)
	}
	const id = "be55ebcb-3a94-413f-9cd2-a911710162bd"
	ctx, err := store.PrepareWorkspaceArchive(t.Context(), id)
	if err != nil {
		t.Fatal(err)
	}
	body := []byte("prepared for a disposable archive")
	prepared, err := store.PrepareBytes(ctx, [][]byte{body})
	if err != nil {
		t.Fatal(err)
	}
	row := turnqueueschema.ChatPendingTurn{ID: "shared", Payload: body}
	if err := db.WithContext(filestore.WithSharedReferences(prepared)).Create(&row).Error; err != nil {
		t.Fatal(err)
	}
	if err := store.RemoveWorkspaceArchive(t.Context(), id); err != nil {
		t.Fatal(err)
	}
	var got turnqueueschema.ChatPendingTurn
	if err := db.Take(&got, "id = ?", row.ID).Error; err != nil || !bytes.Equal(got.Payload, body) {
		t.Fatalf("shared payload: %q %v", got.Payload, err)
	}
}
