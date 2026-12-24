package filestore_test

import (
	"bytes"
	"context"
	"encoding/base64"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"gorm.io/driver/sqlite"
	"gorm.io/gorm"

	"github.com/cocofhu/grasp/internal/databasetest"
	artifactschema "github.com/cocofhu/grasp/plugins/artifact/schema"
	conversationschema "github.com/cocofhu/grasp/plugins/conversation/records/schema"
	"github.com/cocofhu/grasp/plugins/storage/filestore"
)

func fileDB(t *testing.T) *gorm.DB {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(filepath.Join(t.TempDir(), "files.db")), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if err = filestore.Attach(db, databasetest.Bucket(t.TempDir())); err != nil {
		t.Fatal(err)
	}
	if err = db.AutoMigrate(&artifactschema.Artifact{}, &artifactschema.ArtifactVersion{}, &conversationschema.ConversationMessage{}); err != nil {
		t.Fatal(err)
	}
	return db
}

func sharedPayloadPath(t *testing.T, root, ref string) string {
	t.Helper()
	_, digest, err := filestore.Parse(ref)
	if err != nil {
		t.Fatal(err)
	}
	return filepath.Join(root, "sha256", digest[:2], digest)
}

func TestStoreImmutableBytesAndValidation(t *testing.T) {
	root := t.TempDir()
	s, err := filestore.New(databasetest.Bucket(root))
	if err != nil {
		t.Fatal(err)
	}
	body := []byte{0, 1, 255, 8, 0}
	ref, size, err := s.Put(context.Background(), bytes.NewReader(body), filestore.Binary)
	if err != nil || size != int64(len(body)) {
		t.Fatalf("size=%d err=%v", size, err)
	}
	if err = s.Verify(context.Background(), ref); err != nil {
		t.Fatal(err)
	}
	raw, err := s.Read(context.Background(), ref)
	if err != nil || !bytes.Equal(raw, body) {
		t.Fatalf("body=%v err=%v", raw, err)
	}
	for _, invalid := range []string{"../secret", "fileref:v1/text/../../etc/passwd", "fileref:v1/nope/" + strings.Repeat("a", 64)} {
		if _, err = s.Open(context.Background(), invalid); err == nil {
			t.Fatalf("accepted %q", invalid)
		}
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, _, err = s.Put(ctx, bytes.NewReader(body), filestore.Binary); err == nil {
		t.Fatal("cancelled upload succeeded")
	}
	f, err := s.Open(context.Background(), ref)
	if err != nil {
		t.Fatal(err)
	}
	name := sharedPayloadPath(t, root, ref)
	_ = f.Close()
	if err = os.WriteFile(name, []byte("corrupt"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err = s.Verify(context.Background(), ref); err == nil {
		t.Fatal("corruption was not detected")
	}
	if raw, err := s.Read(t.Context(), ref); err == nil || raw != nil {
		t.Fatal("corrupt bytes escaped a full read")
	}
}

func TestPayloadsOnlyPersistReferencesAndKeepReadSemantics(t *testing.T) {
	db := fileDB(t)
	body := "<html>文件正文</html>\n"
	a := artifactschema.Artifact{ID: "a", Name: "page.html", Kind: "html", Content: body, Revision: 3}
	if err := db.Create(&a).Error; err != nil {
		t.Fatal(err)
	}
	var stored string
	if err := db.Table("artifacts").Select("content").Where("id = ?", a.ID).Row().Scan(&stored); err != nil {
		t.Fatal(err)
	}
	if !filestore.IsRef(stored) || strings.Contains(stored, "html>") {
		t.Fatalf("SQL contains body: %q", stored)
	}
	var got artifactschema.Artifact
	if err := db.First(&got, "id = ?", a.ID).Error; err != nil {
		t.Fatal(err)
	}
	if got.Content != body || got.PathRef != stored {
		t.Fatalf("round trip=%+v", got)
	}
}

func TestImageBytesAndVersionsRoundTrip(t *testing.T) {
	db := fileDB(t)
	at := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	image := []byte("\x89PNG\r\n\x1a\nimage bytes")
	encoded := base64.StdEncoding.EncodeToString(image)
	item := artifactschema.Artifact{ID: "image", Name: "shot.png", Kind: "image", Content: encoded, Revision: 7, UpdatedAt: at}
	version := artifactschema.ArtifactVersion{ArtifactID: "image", SessionID: "writer", Kind: "image", Content: encoded, Revision: 2, CreatedAt: at}
	for _, value := range []any{&item, &version} {
		if err := db.Create(value).Error; err != nil {
			t.Fatal(err)
		}
	}
	var got artifactschema.Artifact
	if err := db.Take(&got, "id = ?", item.ID).Error; err != nil || got.Content != encoded || got.Revision != 7 || !got.UpdatedAt.Equal(at) {
		t.Fatalf("image record=%+v err=%v", got, err)
	}
	store, _ := filestore.FromDB(db)
	raw, err := store.Read(context.Background(), got.PathRef)
	if err != nil || !bytes.Equal(raw, image) {
		t.Fatalf("image bytes=%q err=%v", raw, err)
	}
	var stored artifactschema.ArtifactVersion
	if err = db.First(&stored).Error; err != nil || stored.Content != encoded || stored.Revision != 2 || stored.SessionID != "writer" || !stored.CreatedAt.Equal(at) {
		t.Fatalf("version=%+v err=%v", stored, err)
	}
}
