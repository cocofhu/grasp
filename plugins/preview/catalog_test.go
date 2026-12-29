package preview

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"path/filepath"
	"testing"
	"time"

	"gorm.io/gorm"

	"github.com/cocofhu/grasp/internal/databasetest"
	conversationapi "github.com/cocofhu/grasp/plugins/conversation/records/api"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/sessionstate"
	conversationrecords "github.com/cocofhu/grasp/plugins/conversation/records/api/storage"
	conversationschema "github.com/cocofhu/grasp/plugins/conversation/records/schema"
	previewtypes "github.com/cocofhu/grasp/plugins/mcp/api/preview"
	previewschema "github.com/cocofhu/grasp/plugins/preview/schema"
	sandboxrecord "github.com/cocofhu/grasp/plugins/sandbox/records/api/record"
	"github.com/cocofhu/grasp/plugins/sandbox/records/api/sandboxstate"
	"github.com/cocofhu/grasp/plugins/storage/blob"
	"github.com/cocofhu/grasp/plugins/storage/database"
	config "github.com/cocofhu/grasp/plugins/storage/settings"
)

func TestProjectPreviewCatalog(t *testing.T) {
	t.Run("local", func(t *testing.T) { checkProjectCatalog(t, databasetest.TemporarySQLite(t)) })
	for _, server := range []struct {
		driver config.DatabaseDriver
		dsn    func(*testing.T) string
	}{{config.DatabaseDriverMySQL, databasetest.MySQLDSN}, {config.DatabaseDriverPostgres, databasetest.PostgresDSN}} {
		t.Run(string(server.driver), func(t *testing.T) {
			db, err := databasetest.OpenWithFiles(config.DatabaseConfig{Driver: server.driver, DSN: server.dsn(t)}, filepath.Join(t.TempDir(), "files"))
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = database.Close(db) })
			checkProjectCatalog(t, db)
		})
	}
}

func seedProjectCatalog(t *testing.T, s *Service) uint {
	t.Helper()
	ctx, db := t.Context(), s.db
	var sessions []conversationschema.Conversation
	for i := range 230 {
		r := conversationschema.Conversation{ID: fmt.Sprintf("s%03d", i), Title: "preview", UserID: "alice", ProjectID: "p", SpaceID: "root", Status: sessionstate.Closed, UpdatedAt: time.Unix(int64(i+1), 0)}
		switch {
		case i == 0:
			r.SpaceID = "task"
		case i == 1:
			r.UserID = "other"
		case i == 2:
			r.ProjectID = "other"
		case i == 3 || i == 4:
			r.Status = sessionstate.Running
			r.SandboxID = 3
		}
		sessions = append(sessions, r)
		if i < 27 {
			rec := previewtypes.PreviewPort{SessionID: r.ID, Port: 3000, SandboxName: "box", RegisteredAt: time.Now()}
			rec.Healthy = i == 4
			if i == 0 {
				rec.URL = "https://example.org/path?secret=private"
				rec.Port = 0
			}
			if err := s.ReplacePreview(ctx, rec); err != nil {
				t.Fatal(err)
			}
		}
	}
	if err := db.CreateInBatches(&sessions, 10).Error; err != nil {
		t.Fatal(err)
	}
	reg, err := s.ActivePreview("s026")
	if err != nil || reg == nil {
		t.Fatal(err)
	}
	if err := db.Create(&previewschema.PreviewShot{RegistrationID: reg.RegistrationID, ProjectID: "p", Version: "v1"}).Error; err != nil {
		t.Fatal(err)
	}
	return reg.RegistrationID
}

func checkProjectCatalog(t *testing.T, db *gorm.DB) {
	ctx := t.Context()
	lookups := 0
	s := New(db, nil, Options{Sessions: conversationrecords.NewRecords(db), Allocation: func(context.Context, string, string) (conversationapi.ChatBinding, *sandboxrecord.Resident) {
		lookups++
		return conversationapi.ChatBinding{ProjectID: "p"}, &sandboxrecord.Resident{ID: 3, Name: "box", Status: sandboxstate.SandboxStatusRunning}
	}})
	registration := seedProjectCatalog(t, s)
	lookups = 0
	items, total, err := s.ProjectPreviews(ctx, "alice", "p", "", 0, true)
	if err != nil || total != 25 || len(items) != 24 || items[0].SessionID != "s026" || items[0].Thumbnail == nil || items[0].Thumbnail.Version != "v1" || lookups != 1 {
		t.Fatal(total, items, lookups, err)
	}
	for _, item := range items {
		switch item.SessionID {
		case "s003", "s004":
			if item.Healthy == nil || *item.Healthy != (item.SessionID == "s004") {
				t.Fatal("wrong saved probe status", item)
			}
		default:
			if item.Healthy != nil {
				t.Fatal("inactive preview reported a live probe", item)
			}
		}
	}
	items, total, err = s.ProjectPreviews(ctx, "alice", "p", "", 24, true)
	if err != nil || total != 25 || len(items) != 1 || items[0].Domain != "example.org" || items[0].Thumbnail != nil {
		t.Fatal(total, items, err)
	}
	items, total, err = s.ProjectPreviews(ctx, "alice", "p", "root", 0, false)
	if err != nil || total != 24 || len(items) != 24 || items[0].Thumbnail != nil {
		t.Fatal(total, items, err)
	}
	if err := db.Where("id = ?", "s026").Delete(&conversationschema.Conversation{}).Error; err != nil {
		t.Fatal(err)
	}
	if err := s.CollectRetired(ctx); err != nil {
		t.Fatal(err)
	}
	if old, err := s.ActivePreview("s026"); err != nil || old != nil || s.Thumbnail(ctx, registration).Version != "" {
		t.Fatal("retired preview remains", err)
	}
	if other, err := s.ActivePreview("s001"); err != nil || other == nil {
		t.Fatal("other account lost a preview", err)
	}
}

type failDelete struct{ *testImages }

func (b failDelete) Delete(context.Context, blob.Ref) error { return errShot }

func seedPreview(t *testing.T, s *Service, session string) uint {
	ctx, db := t.Context(), s.db
	t.Helper()
	if err := db.Create(&conversationschema.Conversation{ID: session, UserID: "alice", ProjectID: "p"}).Error; err != nil {
		t.Fatal(err)
	}
	if err := s.ReplacePreview(ctx, previewtypes.PreviewPort{SessionID: session, Port: 3000}); err != nil {
		t.Fatal(err)
	}
	p, err := s.ActivePreview(session)
	if err != nil || p == nil {
		t.Fatal(err)
	}
	row := previewschema.PreviewShot{RegistrationID: p.RegistrationID, ProjectID: "p", Version: "v1"}
	for range shotSizes {
		ref, err := s.blobs.Put(ctx, nil, blob.Meta{})
		if err != nil {
			t.Fatal(err)
		}
		row.Files = append(row.Files, ref)
	}
	if err := db.Create(&row).Error; err != nil {
		t.Fatal(err)
	}
	return p.RegistrationID
}

func TestPreviewRetirementAndRetry(t *testing.T) {
	ctx := t.Context()
	db := databasetest.TemporarySQLite(t)
	s := New(db, nil, Options{})
	files := &testImages{}
	s.blobs = files
	a, b := seedPreview(t, s, "a"), seedPreview(t, s, "b")
	if _, _, err := s.ProjectPreviews(ctx, "alice", "p", "", 0, true); !errors.Is(err, errMissingSessions) {
		t.Fatal(err)
	}
	if err := s.CollectRetired(ctx); !errors.Is(err, errMissingSessions) || files.live.Load() != 6 {
		t.Fatal("cleanup requires conversation ownership", err)
	}
	s.opts.Sessions = conversationrecords.NewRecords(db)
	rollback := errors.New("rollback")
	err := db.Transaction(func(tx *gorm.DB) error {
		if err := tx.Where("id = ?", "a").Delete(&conversationschema.Conversation{}).Error; err != nil {
			return err
		}
		return rollback
	})
	if !errors.Is(err, rollback) {
		t.Fatal(err)
	}
	if err := s.CollectRetired(ctx); err != nil || files.live.Load() != 6 {
		t.Fatal(err)
	}
	if _, err := s.ReadShot(ctx, "a", a, "v1", 640); err != nil {
		t.Fatal(err)
	}
	if err := db.Where("id = ?", "a").Delete(&conversationschema.Conversation{}).Error; err != nil {
		t.Fatal(err)
	}
	s.blobs = failDelete{files}
	if err := s.CollectRetired(ctx); err == nil || s.Thumbnail(ctx, a).Version == "" {
		t.Fatal("lost retry record")
	}
	if _, err := s.ReadShot(ctx, "a", a, "v1", 640); err == nil {
		t.Fatal("registration still accessible")
	}
	s.blobs = files
	if err := s.CollectRetired(ctx); err != nil || files.live.Load() != 3 || s.Thumbnail(ctx, a).Version != "" || s.Thumbnail(ctx, b).Version == "" {
		t.Fatal(files.live.Load(), err)
	}
	if err := s.ReplacePreview(ctx, previewtypes.PreviewPort{SessionID: "b", URL: "https://example.org"}); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(3 * time.Second)
	for s.Thumbnail(ctx, b).Version != "" && time.Now().Before(deadline) {
		time.Sleep(time.Millisecond * 10)
	}
	if files.live.Load() != 0 || s.Thumbnail(ctx, b).Version != "" {
		t.Fatal("replacement did not reclaim files")
	}
}

func TestVP8ScalingFlags(t *testing.T) {
	b := make([]byte, 30)
	copy(b, "RIFF")
	binary.LittleEndian.PutUint32(b[4:], 22)
	copy(b[8:], "WEBPVP8 ")
	binary.LittleEndian.PutUint16(b[26:], 640|0x8000)
	binary.LittleEndian.PutUint16(b[28:], 360|0x4000)
	if !shotImage(b, 640) || shotImage(b, 1280) {
		t.Fatal("invalid dimension validation")
	}
}
