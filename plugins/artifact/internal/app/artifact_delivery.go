package app

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/cocofhu/grasp/plugins/artifact/internal/store"
	artifactschema "github.com/cocofhu/grasp/plugins/artifact/schema"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/attachments"
	"github.com/cocofhu/grasp/plugins/storage/database"
)

type ArtifactDeliveryService struct {
	protectedExtensions sync.Map
	db                  database.Handle
	commit              commitDelivery
	replies             attachments.DeliveryReplies
	Arts                *ArtifactService
	CurrentTurn         func(context.Context, string) (attachments.Turn, error)
	NotifySession       func(string)
}

type commitDelivery func(context.Context, database.Handle, attachments.DeliveryReplies, attachments.DeliveryTarget, attachments.Attachment, attachments.DeliveryReceiptWriter) (bool, error)

// NewDelivery uses the catalog's database handle and file size limit.
func (s *ArtifactService) NewDelivery(options attachments.DeliveryOptions, commit commitDelivery) *ArtifactDeliveryService {
	return &ArtifactDeliveryService{db: s.db, commit: commit, replies: options.Replies, Arts: s,
		CurrentTurn: options.CurrentTurn, NotifySession: options.NotifySession}
}

func attachmentOf(a artifactschema.Artifact) attachments.ArtifactAttachment {
	rev := a.Revision
	return attachments.ArtifactAttachment{ArtifactID: a.ID, Revision: rev, Name: a.Name, Kind: a.Kind, MimeType: a.MimeType, SizeBytes: a.SizeBytes}
}

type creatorKey struct{}

func fileTurn(ctx context.Context, turn attachments.Turn) context.Context {
	return context.WithValue(attachments.WithTurn(ctx, turn.TurnID), creatorKey{}, turn.ChatID)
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

func operationKey(turn attachments.Turn, operation string) string {
	return fmt.Sprintf("%x", sha256.Sum256([]byte(turn.SessionID+"\x00"+turn.TurnID+"\x00"+operation)))
}

func validOperation(operation string) bool {
	return strings.TrimSpace(operation) != "" && !strings.ContainsRune(operation, 0)
}

// SendUpload keeps the original turn across both commits. A failed publication
// can resume from the immutable registration, even after another file update.
func (s *ArtifactDeliveryService) SendUpload(ctx context.Context, sessionID string, in attachments.Registration, caption string) (attachments.ArtifactAttachment, error) {
	if len([]rune(strings.TrimSpace(caption))) > 1000 {
		return attachments.ArtifactAttachment{}, errors.New("caption exceeds 1000 characters")
	}
	turn, err := s.current(ctx, sessionID)
	if err != nil {
		return attachments.ArtifactAttachment{}, err
	}
	a, err := s.register(ctx, turn, in)
	if err != nil {
		return attachments.ArtifactAttachment{}, err
	}
	return s.deliver(ctx, turn, in.OperationID, a, caption)
}

func (s *ArtifactDeliveryService) SendExisting(ctx context.Context, sessionID string, ref attachments.FileRef, operation, caption string) (attachments.ArtifactAttachment, error) {
	if strings.TrimSpace(ref.ID) == "" || ref.Revision <= 0 || !validOperation(operation) {
		return attachments.ArtifactAttachment{}, errors.New("file delivery requires an operation ID and a specific revision")
	}
	turn, err := s.current(ctx, sessionID)
	if err != nil {
		return attachments.ArtifactAttachment{}, err
	}
	file, err := s.Arts.OpenFile(ctx, ref.ID, ref.Revision)
	if err != nil {
		return attachments.ArtifactAttachment{}, err
	}
	defer func() { _ = file.Reader.Close() }()
	if local, err := s.Arts.sameGroup(ctx, sessionID, file.Artifact.SessionID); err != nil || !local {
		return attachments.ArtifactAttachment{}, errors.New("artifact not found in current scope")
	}
	a := attachmentOf(file.Artifact)
	a.MimeType = file.MimeType
	return s.deliver(ctx, turn, operation, a, caption)
}

func (s *ArtifactDeliveryService) deliver(ctx context.Context, turn attachments.Turn, operation string, a attachments.ArtifactAttachment, caption string) (attachments.ArtifactAttachment, error) {
	current, err := s.current(ctx, turn.SessionID)
	if err != nil || current != turn {
		return a, errors.New("the originating turn ended; file was saved but was not sent to another turn")
	}
	caption = strings.TrimSpace(caption)
	if len([]rune(caption)) > 1000 {
		return a, errors.New("caption exceeds 1000 characters")
	}
	a.Caption = caption
	row := artifactschema.ArtifactDelivery{ID: operationKey(turn, operation), TurnID: turn.TurnID, SessionID: turn.SessionID, ArtifactAttachment: a, CreatedAt: time.Now()}
	receipt := store.NewDeliveryReceipt(s.db, &row)
	target := attachments.DeliveryTarget{Claim: turn.Claim, SandboxID: turn.SandboxID, SessionID: turn.SessionID, TurnID: turn.TurnID,
		ContextID: turn.ContextID}
	file := deliveredFile(row)
	inserted, err := s.commit(ctx, s.db, s.replies, target, file, receipt)
	if err != nil {
		return a, err
	}
	if !inserted {
		if err := receipt.Reload(ctx); err != nil {
			return a, err
		}
		if row.ArtifactID != a.ArtifactID || row.Revision != a.Revision {
			return attachments.ArtifactAttachment{}, errors.New("operation already delivered a different revision")
		}
		file = deliveredFile(row)
	} else if s.NotifySession != nil {
		s.NotifySession(turn.SessionID)
	}
	return file.Model(), nil
}
