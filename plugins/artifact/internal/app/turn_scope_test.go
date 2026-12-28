package app

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"testing"

	"github.com/cocofhu/grasp/internal/databasetest"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/attachments"
	"github.com/cocofhu/grasp/plugins/storage/database"
)

func TestDeliveryRejectsMissingAndChangedTurns(t *testing.T) {
	ctx := t.Context()
	s := &ArtifactDeliveryService{}
	if _, err := s.SendExisting(ctx, "source", attachments.FileRef{ID: "id", Revision: 1}, "send", ""); err == nil {
		t.Fatal("delivery without a session")
	}
	s.CurrentTurn = func(context.Context, string) (attachments.Turn, error) {
		return attachments.Turn{SessionID: "sibling", TurnID: "other"}, nil
	}
	if _, err := s.SendUpload(ctx, "source", attachments.Registration{}, ""); err == nil {
		t.Fatal("another chat was allowed to send a file")
	}
	before := attachments.Turn{SessionID: "source", TurnID: "first"}
	if _, err := s.deliver(ctx, before, "send", attachments.ArtifactAttachment{}, ""); err == nil {
		t.Fatal("an attachment crossed a turn boundary")
	}
	s.CurrentTurn = func(context.Context, string) (attachments.Turn, error) { return before, nil }
	caption := strings.Repeat("x", 1001)
	if _, err := s.deliver(ctx, before, "send", attachments.ArtifactAttachment{}, caption); err == nil {
		t.Fatal("oversized attachment caption")
	}
	if _, err := s.SendUpload(ctx, "source", attachments.Registration{}, caption); err == nil {
		t.Fatal("oversized file caption")
	}
	refused := errors.New("turn revoked")
	s.CurrentTurn = func(context.Context, string) (attachments.Turn, error) { return attachments.Turn{}, refused }
	if _, err := s.SendUpload(ctx, "source", attachments.Registration{}, ""); !errors.Is(err, refused) {
		t.Fatalf("upload after revocation: %v", err)
	}
}

func TestChatFileRevisionIsPinnedWhenSendingExistingArtifact(t *testing.T) {
	root := t.TempDir()
	db, err := databasetest.OpenWithFiles(databasetest.SQLite(filepath.Join(root, "files.db")), filepath.Join(root, "blobs"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = database.Close(db) })
	f := newDeliveryFixture(t, db)
	s := f.service
	s.NotifySession = nil
	s.Arts = deliveryArtifacts(db)
	f.turn = attachments.Turn{SessionID: deliverySessionID, TurnID: "upload"}
	for _, name := range []string{"sample.md", "sample.csv", "sample.yaml", "sample.json"} {
		file, err := s.Arts.SaveFile(attachments.WithTurn(t.Context(), f.turn.TurnID), deliverySessionID, name, strings.NewReader("summary"))
		if err != nil || file.Name != name || file.Revision != 1 {
			t.Fatalf("file %s: %+v %v", name, file, err)
		}
		sent, err := s.SendExisting(t.Context(), deliverySessionID, attachments.FileRef{ID: file.ID, Revision: 1}, name, "for review")
		if err != nil || sent.Caption != "for review" || sent.Revision != 1 {
			t.Fatalf("file %s: %+v %v", name, sent, err)
		}
	}
	foreign, err := s.Arts.SaveFile(t.Context(), "sibling", "private", strings.NewReader("hidden"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.SendExisting(t.Context(), deliverySessionID, attachments.FileRef{ID: foreign.ID, Revision: 1}, "foreign", ""); err == nil {
		t.Fatal("sent a sibling artifact")
	}
}
