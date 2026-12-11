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
	"gorm.io/gorm"
)

// ArtifactTurn is frozen before starting an import and revalidated before
// publishing. A late upload must never attach itself to the next human turn.
type ArtifactTurn struct {
	SessionID  string
	TurnID     string
	ContextID  string
	Lane       string
	SandboxID  uint
	StateRunID uint
	Iteration  int
}

type ArtifactDeliveryService struct {
	db          database.Handle
	commit      api.DeliveryCommitter
	Arts        *ArtifactService
	OpenSource  func(context.Context, string, string, string) (io.ReadCloser, string, error)
	FileScope   func(context.Context, string, string) (context.Context, error)
	CurrentTurn func(string, string) (ArtifactTurn, error)
	Published   func(string, string, ArtifactTurn, models.ArtifactAttachment)
}

func NewFileDeliveryService(db *gorm.DB, arts *ArtifactService, open func(context.Context, string, string, string) (io.ReadCloser, string, error), commit api.DeliveryCommitter) *ArtifactDeliveryService {
	return &ArtifactDeliveryService{db: database.NewHandle(db), commit: commit, Arts: arts, OpenSource: open}
}

func attachmentOf(a models.Artifact) models.ArtifactAttachment {
	rev := a.Revision
	if rev < 1 {
		rev = 1
	}
	return models.ArtifactAttachment{ArtifactID: a.ID, Revision: rev, Name: a.Name, Kind: a.Kind, MimeType: a.MimeType, SizeBytes: a.SizeBytes}
}

func (s *ArtifactDeliveryService) Import(ctx context.Context, runID, nodeID, path, name string) (models.ArtifactAttachment, error) {
	if strings.TrimSpace(path) == "" {
		return models.ArtifactAttachment{}, errors.New("path is required")
	}
	if name == "" {
		name = filepath.Base(path)
	}
	if s.FileScope != nil {
		scoped, err := s.FileScope(ctx, runID, nodeID)
		if err != nil {
			return models.ArtifactAttachment{}, err
		}
		ctx = scoped
	}
	r, session, err := s.OpenSource(ctx, runID, nodeID, path)
	if err != nil {
		return models.ArtifactAttachment{}, err
	}
	defer func() { _ = r.Close() }()
	a, err := s.Arts.SaveFile(ctx, runID, nodeID, name, session, r)
	return attachmentOf(a), err
}

func (s *ArtifactDeliveryService) current(runID, nodeID string) (ArtifactTurn, error) {
	if s.CurrentTurn == nil {
		return ArtifactTurn{}, errors.New("file delivery has no active conversation")
	}
	turn, err := s.CurrentTurn(runID, nodeID)
	if err != nil {
		return turn, err
	}
	if turn.TurnID == "" {
		return turn, errors.New("file delivery requires an active turn")
	}
	return turn, nil
}

func (s *ArtifactDeliveryService) SendFile(ctx context.Context, runID, nodeID, path, name, caption string) (models.ArtifactAttachment, error) {
	if len([]rune(strings.TrimSpace(caption))) > 1000 {
		return models.ArtifactAttachment{}, errors.New("caption exceeds 1000 characters")
	}
	turn, err := s.current(runID, nodeID)
	if err != nil {
		return models.ArtifactAttachment{}, err
	}
	a, err := s.Import(ctx, runID, nodeID, path, name)
	if err != nil {
		return a, err
	}
	return s.deliver(ctx, runID, nodeID, turn, a, caption)
}

func (s *ArtifactDeliveryService) SendExisting(ctx context.Context, runID, nodeID, id string, revision int, caption string) (models.ArtifactAttachment, error) {
	turn, err := s.current(runID, nodeID)
	if err != nil {
		return models.ArtifactAttachment{}, err
	}
	file, err := s.Arts.OpenFile(ctx, id, revision)
	if err != nil {
		return models.ArtifactAttachment{}, err
	}
	defer func() { _ = file.Reader.Close() }()
	if file.Artifact.RunID != runID {
		return models.ArtifactAttachment{}, errors.New("artifact not found in current scope")
	}
	a := attachmentOf(file.Artifact)
	a.MimeType = file.MimeType
	return s.deliver(ctx, runID, nodeID, turn, a, caption)
}

func (s *ArtifactDeliveryService) deliver(ctx context.Context, runID, nodeID string, turn ArtifactTurn, a models.ArtifactAttachment, caption string) (models.ArtifactAttachment, error) {
	current, err := s.current(runID, nodeID)
	if err != nil || current != turn {
		return a, errors.New("the originating turn ended; file was saved but was not sent to another turn")
	}
	caption = strings.TrimSpace(caption)
	if len([]rune(caption)) > 1000 {
		return a, errors.New("caption exceeds 1000 characters")
	}
	a.Caption = caption
	key := sha256.Sum256([]byte(fmt.Sprintf("%s\x00%s\x00%s\x00%s\x00%d", runID, nodeID, turn.TurnID, a.ArtifactID, a.Revision)))
	row := models.ArtifactDelivery{ID: "delivery-" + hex.EncodeToString(key[:]), RunID: runID, NodeID: nodeID, TurnID: turn.TurnID, SessionID: turn.SessionID, StateRunID: turn.StateRunID, Iteration: turn.Iteration, ArtifactAttachment: a, CreatedAt: time.Now()}
	receipt := store.NewDeliveryReceipt(s.db, &row)
	target := api.DeliveryTarget{RunID: runID, NodeID: nodeID, SessionID: turn.SessionID, TurnID: turn.TurnID,
		ContextID: turn.ContextID, StateRunID: turn.StateRunID, Iteration: turn.Iteration}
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
		s.Published(runID, nodeID, turn, a)
	}
	return a, nil
}
