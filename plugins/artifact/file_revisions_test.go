package artifact_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"strings"
	"testing"

	"github.com/cocofhu/grasp/internal/databasetest"
	"github.com/cocofhu/grasp/plugins/artifact/artifacttest"
	"github.com/cocofhu/grasp/plugins/artifact/internal/delivery"
	artifactschema "github.com/cocofhu/grasp/plugins/artifact/schema"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/attachments"
	conversation "github.com/cocofhu/grasp/plugins/conversation/records/api/storage"
	conversationschema "github.com/cocofhu/grasp/plugins/conversation/records/schema"
	"github.com/cocofhu/grasp/plugins/storage/filestore"
)

func TestArtifactFileImportVersionsAndSQLReferences(t *testing.T) {
	db := databasetest.TemporarySQLite(t)
	s := artifacttest.New(t, db, 0).Store
	ctx := context.Background()
	first := []byte("%PDF-1.7\noriginal PDF bytes\n")
	a, err := s.SaveFile(ctx, "session", "报告.pdf", bytes.NewReader(first))
	if err != nil {
		t.Fatal(err)
	}
	if a.Kind != "pdf" || a.MimeType != "application/pdf" || a.SizeBytes != len(first) || a.Revision != 1 || a.Content != "" {
		t.Fatalf("artifact=%+v", a)
	}
	var raw string
	if err = db.Table("artifacts").Select("content").Where("id = ?", a.ID).Row().Scan(&raw); err != nil {
		t.Fatal(err)
	}
	if !filestore.IsRef(raw) {
		t.Fatalf("SQL contains file: %q", raw)
	}
	unchanged, err := s.SaveFile(ctx, "session", "报告.pdf", bytes.NewReader(first))
	if err != nil || unchanged.ID != a.ID || unchanged.Revision != 1 {
		t.Fatalf("idempotent write=%+v err=%v", unchanged, err)
	}
	second := []byte("%PDF-1.7\nupdated PDF bytes\n")
	a, err = s.SaveFile(ctx, "session", "报告.pdf", bytes.NewReader(second))
	if err != nil || a.Revision != 2 {
		t.Fatalf("update=%+v err=%v", a, err)
	}
	for rev, want := range map[int][]byte{1: first, 2: second} {
		file, err := s.OpenFile(ctx, a.ID, rev)
		if err != nil {
			t.Fatal(err)
		}
		got, err := io.ReadAll(file.Reader)
		_ = file.Reader.Close()
		if err != nil || !bytes.Equal(got, want) || file.Artifact.Revision != rev {
			t.Fatalf("rev=%d got=%q err=%v", rev, got, err)
		}
	}
	versions, listErr := s.ListVersions(t.Context(), a.ID)
	if listErr != nil {
		t.Fatal(listErr)
	}
	if len(versions) != 1 || versions[0].Revision != 1 {
		t.Fatalf("versions=%+v", versions)
	}
	for _, name := range []string{"../bad.pdf", "", "bad\nname.pdf"} {
		if _, err = s.SaveFile(ctx, "session", name, bytes.NewReader(first)); err == nil {
			t.Fatalf("accepted %q", name)
		}
	}
}

func TestArtifactDeliveryDurableIdempotentAndTurnBound(t *testing.T) {
	db := databasetest.TemporarySQLite(t)
	arts := artifacttest.New(t, db, 0).Store
	s := arts.NewDelivery(attachments.DeliveryOptions{Replies: conversation.NewFileDeliveryReplies(db)}, delivery.Commit)
	turn := attachments.Turn{SessionID: "conversation-session", TurnID: "human-1", SandboxID: 3}
	if err := db.Create(&conversationschema.Conversation{ID: turn.SessionID}).Error; err != nil {
		t.Fatal(err)
	}
	s.CurrentTurn = func(context.Context, string) (attachments.Turn, error) { return turn, nil }
	s.OpenSource = func(context.Context, string, string) (io.ReadCloser, string, error) {
		return io.NopCloser(strings.NewReader("%PDF-1.7\nreport")), "conversation-session", nil
	}
	ctx := context.Background()
	a, err := s.SendFile(ctx, "conversation-session", "report.pdf", "", "Result")
	if err != nil {
		t.Fatal(err)
	}
	duplicate, err := s.SendFile(ctx, "conversation-session", "report.pdf", "", "Result")
	if err != nil || a != duplicate {
		t.Fatalf("duplicate=%+v err=%v", duplicate, err)
	}
	var count int64
	db.Model(&artifactschema.ArtifactDelivery{}).Count(&count)
	if count != 1 {
		t.Fatalf("delivery count=%d", count)
	}
	var message conversationschema.ConversationMessage
	if err = db.First(&message, "id = ?", "reply:human-1").Error; err != nil {
		t.Fatal(err)
	}
	if len(message.Files) != 1 || message.Files[0] != a || message.TurnID != "human-1" {
		t.Fatalf("durable reply=%+v", message)
	}
	encoded, _ := json.Marshal(message)
	if bytes.Contains(encoded, []byte(filestore.Prefix)) || bytes.Contains(encoded, []byte("%PDF")) {
		t.Fatalf("message exposes storage or bytes: %s", encoded)
	}
	s.OpenSource = func(context.Context, string, string) (io.ReadCloser, string, error) {
		turn.TurnID = "human-2"
		return io.NopCloser(strings.NewReader("%PDF-1.7\nnew report")), "conversation-session", nil
	}
	if _, err = s.SendFile(ctx, "conversation-session", "new.pdf", "", "late"); err == nil {
		t.Fatal("late import attached to another turn")
	}
	db.Model(&artifactschema.ArtifactDelivery{}).Count(&count)
	if count != 1 {
		t.Fatalf("late delivery count=%d", count)
	}
	s.CurrentTurn = func(context.Context, string) (attachments.Turn, error) {
		return attachments.Turn{}, errors.New("turn ended")
	}
	if _, err = s.SendExisting(ctx, "conversation-session", a.ArtifactID, 1, ""); err == nil {
		t.Fatal("sent without active turn")
	}
}
