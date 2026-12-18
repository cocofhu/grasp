package app

import (
	"context"
	"errors"
	"io"
	"path/filepath"
	"strings"
	"testing"

	"github.com/cocofhu/grasp/internal/artifact/api"
	"github.com/cocofhu/grasp/internal/config"
	"github.com/cocofhu/grasp/internal/database"
	"github.com/cocofhu/grasp/internal/databasetest"
	"github.com/cocofhu/grasp/internal/models"
)

func TestDeliveryRejectsMissingAndChangedTurns(t *testing.T) {
	ctx := t.Context()
	s := &ArtifactDeliveryService{}
	if _, err := s.SendExisting(ctx, "source", "solo", "id", 1, ""); err == nil {
		t.Fatal("delivery without a session")
	}
	s.CurrentTurn = func(string, string) (ArtifactTurn, error) {
		return ArtifactTurn{SessionID: "sibling", TurnID: "other"}, nil
	}
	if _, err := s.SendFile(ctx, "source", "solo", "file", "", ""); err == nil {
		t.Fatal("another chat was allowed to send a file")
	}
	before := ArtifactTurn{SessionID: "source", TurnID: "first"}
	if _, err := s.deliver(ctx, "source", "solo", before, models.ArtifactAttachment{}, ""); err == nil {
		t.Fatal("an attachment crossed a turn boundary")
	}
	s.CurrentTurn = func(string, string) (ArtifactTurn, error) { return before, nil }
	caption := strings.Repeat("x", 1001)
	if _, err := s.deliver(ctx, "source", "solo", before, models.ArtifactAttachment{}, caption); err == nil {
		t.Fatal("oversized attachment caption")
	}
	if _, err := s.SendFile(ctx, "source", "solo", "file", "", caption); err == nil {
		t.Fatal("oversized file caption")
	}
	if _, err := s.Import(ctx, "source", "solo", " ", ""); err == nil {
		t.Fatal("blank file path")
	}
}

func TestDeliveryImportChecksTheGuestAndSession(t *testing.T) {
	s := &ArtifactDeliveryService{}
	refused := errors.New("turn revoked")
	s.CurrentTurn = func(string, string) (ArtifactTurn, error) { return ArtifactTurn{}, refused }
	if _, err := s.Import(t.Context(), "source", "solo", "file", ""); !errors.Is(err, refused) {
		t.Fatalf("import after revocation: %v", err)
	}
	s.CurrentTurn = func(string, string) (ArtifactTurn, error) {
		return ArtifactTurn{SessionID: "source", TurnID: "active"}, nil
	}
	s.OpenSource = func(ctx context.Context, _, _, _ string) (io.ReadCloser, string, error) {
		if api.TurnID(ctx) != "active" {
			t.Error("missing turn scope")
		}
		return nil, "", refused
	}
	if _, err := s.SendFile(t.Context(), "source", "solo", "file", "", ""); !errors.Is(err, refused) {
		t.Fatalf("unexpected guest error: %v", err)
	}
	s.OpenSource = func(context.Context, string, string, string) (io.ReadCloser, string, error) {
		return io.NopCloser(strings.NewReader("private")), "sibling", nil
	}
	if _, err := s.Import(t.Context(), "source", "solo", "path/file", ""); err == nil {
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
	s.Published = nil
	s.Arts = NewArtifactService(db)
	f.turn = ArtifactTurn{SessionID: deliveryRunID, TurnID: "upload"}
	s.OpenSource = func(ctx context.Context, run, _, path string) (io.ReadCloser, string, error) {
		return io.NopCloser(strings.NewReader("summary")), run, nil
	}
	for _, name := range []string{"sample.md", "sample.csv", "sample.yaml", "sample.json"} {
		file, err := s.Import(t.Context(), deliveryRunID, "solo", "reports/"+name, "")
		if err != nil || file.Name != name || file.Revision != 1 {
			t.Fatalf("file %s: %+v %v", name, file, err)
		}
		sent, err := s.SendExisting(t.Context(), deliveryRunID, "solo", file.ArtifactID, 1, "for review")
		if err != nil || sent.Caption != "for review" || sent.Revision != 1 {
			t.Fatalf("file %s: %+v %v", name, sent, err)
		}
	}
	foreign, err := s.Arts.SaveFile(t.Context(), "sibling", "solo", "private", "sibling", strings.NewReader("hidden"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.SendExisting(t.Context(), deliveryRunID, "solo", foreign.ID, 1, ""); err == nil {
		t.Fatal("sent a sibling artifact")
	}
}
