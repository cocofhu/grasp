package app

import (
	"context"
	"errors"
	"io"
	"path/filepath"
	"strings"
	"testing"

	"github.com/cocofhu/grasp/internal/databasetest"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/attachments"
	"github.com/cocofhu/grasp/plugins/storage/database"
	config "github.com/cocofhu/grasp/plugins/storage/settings"
)

func TestDeliveryRejectsMissingAndChangedTurns(t *testing.T) {
	ctx := t.Context()
	s := &ArtifactDeliveryService{}
	if _, err := s.SendExisting(ctx, "source", "id", 1, ""); err == nil {
		t.Fatal("delivery without a session")
	}
	s.CurrentTurn = func(context.Context, string) (attachments.Turn, error) {
		return attachments.Turn{SessionID: "sibling", TurnID: "other"}, nil
	}
	if _, err := s.SendFile(ctx, "source", "file", "", ""); err == nil {
		t.Fatal("another chat was allowed to send a file")
	}
	before := attachments.Turn{SessionID: "source", TurnID: "first"}
	if _, err := s.deliver(ctx, "source", before, attachments.ArtifactAttachment{}, ""); err == nil {
		t.Fatal("an attachment crossed a turn boundary")
	}
	s.CurrentTurn = func(context.Context, string) (attachments.Turn, error) { return before, nil }
	caption := strings.Repeat("x", 1001)
	if _, err := s.deliver(ctx, "source", before, attachments.ArtifactAttachment{}, caption); err == nil {
		t.Fatal("oversized attachment caption")
	}
	if _, err := s.SendFile(ctx, "source", "file", "", caption); err == nil {
		t.Fatal("oversized file caption")
	}
	if _, err := s.Import(ctx, "source", " ", ""); err == nil {
		t.Fatal("blank file path")
	}
}

func TestDeliveryImportChecksTheGuestAndSession(t *testing.T) {
	s := &ArtifactDeliveryService{}
	refused := errors.New("turn revoked")
	s.CurrentTurn = func(context.Context, string) (attachments.Turn, error) { return attachments.Turn{}, refused }
	if _, err := s.Import(t.Context(), "source", "file", ""); !errors.Is(err, refused) {
		t.Fatalf("import after revocation: %v", err)
	}
	s.CurrentTurn = func(context.Context, string) (attachments.Turn, error) {
		return attachments.Turn{SessionID: "source", TurnID: "active"}, nil
	}
	s.OpenSource = func(ctx context.Context, _, _ string) (io.ReadCloser, string, error) {
		if attachments.TurnID(ctx) != "active" {
			t.Error("missing turn scope")
		}
		return nil, "", refused
	}
	if _, err := s.SendFile(t.Context(), "source", "file", "", ""); !errors.Is(err, refused) {
		t.Fatalf("unexpected guest error: %v", err)
	}
	s.OpenSource = func(context.Context, string, string) (io.ReadCloser, string, error) {
		return io.NopCloser(strings.NewReader("private")), "sibling", nil
	}
	if _, err := s.Import(t.Context(), "source", "path/file", ""); err == nil {
		t.Fatal("a sibling guest substituted the file")
	}
}

func TestChatFileRevisionIsPinnedWhenSendingExistingArtifact(t *testing.T) {
	root := t.TempDir()
	db, err := databasetest.OpenWithFiles(config.DatabaseConfig{Driver: config.DatabaseDriverSQLite, Path: filepath.Join(root, "files.db")}, filepath.Join(root, "blobs"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = database.Close(db) })
	f := newDeliveryFixture(t, db)
	s := f.service
	s.NotifySession = nil
	s.Arts = NewArtifactService(db)
	f.turn = attachments.Turn{SessionID: deliverySessionID, TurnID: "upload"}
	s.OpenSource = func(ctx context.Context, run, path string) (io.ReadCloser, string, error) {
		return io.NopCloser(strings.NewReader("summary")), run, nil
	}
	for _, name := range []string{"sample.md", "sample.csv", "sample.yaml", "sample.json"} {
		file, err := s.Import(t.Context(), deliverySessionID, "reports/"+name, "")
		if err != nil || file.Name != name || file.Revision != 1 {
			t.Fatalf("file %s: %+v %v", name, file, err)
		}
		sent, err := s.SendExisting(t.Context(), deliverySessionID, file.ArtifactID, 1, "for review")
		if err != nil || sent.Caption != "for review" || sent.Revision != 1 {
			t.Fatalf("file %s: %+v %v", name, sent, err)
		}
	}
	foreign, err := s.Arts.SaveFile(t.Context(), "sibling", "private", strings.NewReader("hidden"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.SendExisting(t.Context(), deliverySessionID, foreign.ID, 1, ""); err == nil {
		t.Fatal("sent a sibling artifact")
	}
}
