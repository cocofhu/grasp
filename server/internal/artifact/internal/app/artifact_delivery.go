package app

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"path/filepath"
	"strings"
	"time"

	"github.com/cocofhu/grasp/internal/artifact/api"
	"github.com/cocofhu/grasp/internal/artifact/internal/store"
	"github.com/cocofhu/grasp/internal/database"
	"github.com/cocofhu/grasp/internal/models"
)

// ArtifactTurn is frozen before starting an import and revalidated before
// publishing. A late upload must never attach itself to the next human turn.
type ArtifactTurn struct {
	SessionID string
	TurnID    string
	ContextID string

	SandboxID uint
}

type ArtifactDeliveryService struct {
	db         database.Handle
	commit     api.DeliveryCommitter
	Arts       *ArtifactService
	OpenSource func(context.Context, string, string) (io.ReadCloser, string, error)

	CurrentTurn func(string) (ArtifactTurn, error)
	Published   func(ArtifactTurn, models.ArtifactAttachment)
}

// NewDelivery uses the same database handle and file limits as the session store.
func (s *ArtifactService) NewDelivery(open func(context.Context, string, string) (io.ReadCloser, string, error), commit api.DeliveryCommitter) *ArtifactDeliveryService {
	return &ArtifactDeliveryService{db: s.db, commit: commit, Arts: s, OpenSource: open}
}

func attachmentOf(a models.Artifact) models.ArtifactAttachment {
	rev := a.Revision
	if rev < 1 {
		rev = 1
	}
	return models.ArtifactAttachment{ArtifactID: a.ID, Revision: rev, Name: a.Name, Kind: a.Kind, MimeType: a.MimeType, SizeBytes: a.SizeBytes}
}

func (s *ArtifactDeliveryService) Import(ctx context.Context, sessionID, path, name string) (models.ArtifactAttachment, error) {
	if strings.TrimSpace(path) == "" {
		return models.ArtifactAttachment{}, errors.New("path is required")
	}
	if name == "" {
		name = filepath.Base(path)
	}
	if api.TurnID(ctx) == "" && s.CurrentTurn != nil {
		turn, err := s.current(sessionID)
		if err != nil {
			return models.ArtifactAttachment{}, err
		}
		ctx = api.WithTurn(ctx, turn.TurnID)
	}
	r, session, err := s.OpenSource(ctx, sessionID, path)
	if err != nil {
		return models.ArtifactAttachment{}, err
	}
	defer func() { _ = r.Close() }()
	if session != sessionID || session == "" {
		return models.ArtifactAttachment{}, errors.New("source does not belong to this session")
	}
	a, err := s.Arts.SaveFile(ctx, sessionID, name, r)
	return attachmentOf(a), err
}

func (s *ArtifactDeliveryService) current(sessionID string) (ArtifactTurn, error) {
	if s.CurrentTurn == nil {
		return ArtifactTurn{}, errors.New("file delivery has no active conversation")
	}
	turn, err := s.CurrentTurn(sessionID)
	if err != nil {
		return turn, err
	}
	if turn.TurnID == "" || turn.SessionID != sessionID || sessionID == "" {
		return turn, errors.New("file delivery requires an active turn")
	}
	return turn, nil
}

func (s *ArtifactDeliveryService) SendFile(ctx context.Context, sessionID, path, name, caption string) (models.ArtifactAttachment, error) {
	if len([]rune(strings.TrimSpace(caption))) > 1000 {
		return models.ArtifactAttachment{}, errors.New("caption exceeds 1000 characters")
	}
	turn, err := s.current(sessionID)
	if err != nil {
		return models.ArtifactAttachment{}, err
	}
	a, err := s.Import(api.WithTurn(ctx, turn.TurnID), sessionID, path, name)
	if err != nil {
		return a, err
	}
	return s.deliver(ctx, sessionID, turn, a, caption)
}

func (s *ArtifactDeliveryService) SendExisting(ctx context.Context, sessionID, id string, revision int, caption string) (models.ArtifactAttachment, error) {
	turn, err := s.current(sessionID)
	if err != nil {
		return models.ArtifactAttachment{}, err
	}
	file, err := s.Arts.OpenFile(ctx, id, revision)
	if err != nil {
		return models.ArtifactAttachment{}, err
	}
	defer func() { _ = file.Reader.Close() }()
	if file.Artifact.SessionID != sessionID {
		return models.ArtifactAttachment{}, errors.New("artifact not found in current scope")
	}
	a := attachmentOf(file.Artifact)
	a.MimeType = file.MimeType
	return s.deliver(ctx, sessionID, turn, a, caption)
}

func (s *ArtifactDeliveryService) deliver(ctx context.Context, sessionID string, turn ArtifactTurn, a models.ArtifactAttachment, caption string) (models.ArtifactAttachment, error) {
	current, err := s.current(sessionID)
	if err != nil || current != turn {
		return a, errors.New("the originating turn ended; file was saved but was not sent to another turn")
	}
	caption = strings.TrimSpace(caption)
	if len([]rune(caption)) > 1000 {
		return a, errors.New("caption exceeds 1000 characters")
	}
	a.Caption = caption
	key := sha256.Sum256([]byte(fmt.Sprintf("%s\x00%s\x00%s\x00%d", sessionID, turn.TurnID, a.ArtifactID, a.Revision)))
	row := models.ArtifactDelivery{ID: "delivery-" + hex.EncodeToString(key[:]), TurnID: turn.TurnID, SessionID: turn.SessionID, ArtifactAttachment: a, CreatedAt: time.Now()}
	receipt := store.NewDeliveryReceipt(s.db, &row)
	target := api.DeliveryTarget{SessionID: turn.SessionID, TurnID: turn.TurnID,
		ContextID: turn.ContextID}
	inserted, err := s.commit.CommitDelivery(ctx, target, ToAttachment(a), receipt)
	if err != nil {
		return a, err
	}
	if !inserted {
		if err := receipt.Reload(ctx); err != nil {
			return a, err
		}
		a = row.ArtifactAttachment
	} else if s.Published != nil {
		s.Published(turn, a)
	}
	return a, nil
}
