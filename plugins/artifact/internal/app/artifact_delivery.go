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

	"github.com/cocofhu/grasp/plugins/artifact/internal/store"
	artifactschema "github.com/cocofhu/grasp/plugins/artifact/schema"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/attachments"
	"github.com/cocofhu/grasp/plugins/storage/database"
)

type ArtifactDeliveryService struct {
	db         database.Handle
	commit     commitDelivery
	replies    attachments.DeliveryReplies
	Arts       *ArtifactService
	OpenSource func(context.Context, string, string) (io.ReadCloser, string, error)

	CurrentTurn   func(context.Context, string) (attachments.Turn, error)
	NotifySession func(string)
}

type commitDelivery func(context.Context, database.Handle, attachments.DeliveryReplies, attachments.DeliveryTarget, attachments.Attachment, attachments.DeliveryReceiptWriter) (bool, error)

// NewDelivery uses the catalog's database handle and file size limit.
func (s *ArtifactService) NewDelivery(options attachments.DeliveryOptions, commit commitDelivery) *ArtifactDeliveryService {
	return &ArtifactDeliveryService{db: s.db, commit: commit, replies: options.Replies, Arts: s, OpenSource: options.Open,
		CurrentTurn: options.CurrentTurn, NotifySession: options.NotifySession}
}

func attachmentOf(a artifactschema.Artifact) attachments.ArtifactAttachment {
	rev := a.Revision
	return attachments.ArtifactAttachment{ArtifactID: a.ID, Revision: rev, Name: a.Name, Kind: a.Kind, MimeType: a.MimeType, SizeBytes: a.SizeBytes}
}

func (s *ArtifactDeliveryService) Import(ctx context.Context, sessionID, path, name string) (attachments.ArtifactAttachment, error) {
	if strings.TrimSpace(path) == "" {
		return attachments.ArtifactAttachment{}, errors.New("path is required")
	}
	if name == "" {
		name = filepath.Base(path)
	}
	if attachments.TurnID(ctx) == "" {
		var err error
		ctx, err = s.WithCurrentTurn(ctx, sessionID)
		if err != nil {
			return attachments.ArtifactAttachment{}, err
		}
	}
	r, session, err := s.OpenSource(ctx, sessionID, path)
	if err != nil {
		return attachments.ArtifactAttachment{}, err
	}
	defer func() { _ = r.Close() }()
	if session != sessionID || session == "" {
		return attachments.ArtifactAttachment{}, errors.New("source does not belong to this session")
	}
	a, err := s.Arts.SaveFile(ctx, sessionID, name, r)
	return attachmentOf(a), err
}

type creatorKey struct{}

func fileTurn(ctx context.Context, turn attachments.Turn) context.Context {
	return context.WithValue(attachments.WithTurn(ctx, turn.TurnID), creatorKey{}, turn.ChatID)
}

// WithCurrentTurn pins both inline writes and sandbox imports to their origin.
func (s *ArtifactDeliveryService) WithCurrentTurn(ctx context.Context, sessionID string) (context.Context, error) {
	turn, err := s.current(ctx, sessionID)
	if err != nil {
		return ctx, err
	}
	return fileTurn(ctx, turn), nil
}

func (s *ArtifactDeliveryService) current(ctx context.Context, sessionID string) (attachments.Turn, error) {
	if s.CurrentTurn == nil {
		return attachments.Turn{}, errors.New("file delivery has no active conversation")
	}
	turn, err := s.CurrentTurn(ctx, sessionID)
	if err != nil {
		return turn, err
	}
	if turn.TurnID == "" || turn.SessionID != sessionID || sessionID == "" {
		return turn, errors.New("file delivery requires an active turn")
	}
	return turn, nil
}

func (s *ArtifactDeliveryService) SendFile(ctx context.Context, sessionID, path, name, caption string) (attachments.ArtifactAttachment, error) {
	if len([]rune(strings.TrimSpace(caption))) > 1000 {
		return attachments.ArtifactAttachment{}, errors.New("caption exceeds 1000 characters")
	}
	turn, err := s.current(ctx, sessionID)
	if err != nil {
		return attachments.ArtifactAttachment{}, err
	}
	a, err := s.Import(fileTurn(ctx, turn), sessionID, path, name)
	if err != nil {
		return a, err
	}
	return s.deliver(ctx, sessionID, turn, a, caption)
}

func (s *ArtifactDeliveryService) SendExisting(ctx context.Context, sessionID, id string, revision int, caption string) (attachments.ArtifactAttachment, error) {
	turn, err := s.current(ctx, sessionID)
	if err != nil {
		return attachments.ArtifactAttachment{}, err
	}
	file, err := s.Arts.OpenFile(ctx, id, revision)
	if err != nil {
		return attachments.ArtifactAttachment{}, err
	}
	defer func() { _ = file.Reader.Close() }()
	if file.Artifact.SessionID != sessionID {
		return attachments.ArtifactAttachment{}, errors.New("artifact not found in current scope")
	}
	a := attachmentOf(file.Artifact)
	a.MimeType = file.MimeType
	return s.deliver(ctx, sessionID, turn, a, caption)
}

func (s *ArtifactDeliveryService) deliver(ctx context.Context, sessionID string, turn attachments.Turn, a attachments.ArtifactAttachment, caption string) (attachments.ArtifactAttachment, error) {
	current, err := s.current(ctx, sessionID)
	if err != nil || current != turn {
		return a, errors.New("the originating turn ended; file was saved but was not sent to another turn")
	}
	caption = strings.TrimSpace(caption)
	if len([]rune(caption)) > 1000 {
		return a, errors.New("caption exceeds 1000 characters")
	}
	a.Caption = caption
	key := sha256.Sum256([]byte(fmt.Sprintf("%s\x00%s\x00%s\x00%d", sessionID, turn.TurnID, a.ArtifactID, a.Revision)))
	row := artifactschema.ArtifactDelivery{ID: "delivery-" + hex.EncodeToString(key[:]), TurnID: turn.TurnID, SessionID: turn.SessionID, ArtifactAttachment: a, CreatedAt: time.Now()}
	receipt := store.NewDeliveryReceipt(s.db, &row)
	target := attachments.DeliveryTarget{Claim: turn.Claim, SandboxID: turn.SandboxID, SessionID: turn.SessionID, TurnID: turn.TurnID,
		ContextID: turn.ContextID}
	inserted, err := s.commit(ctx, s.db, s.replies, target, ToAttachment(a), receipt)
	if err != nil {
		return a, err
	}
	if !inserted {
		if err := receipt.Reload(ctx); err != nil {
			return a, err
		}
		a = row.ArtifactAttachment
	} else if s.NotifySession != nil {
		s.NotifySession(turn.SessionID)
	}
	return a, nil
}
