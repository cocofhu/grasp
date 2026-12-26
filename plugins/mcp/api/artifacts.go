package api

import (
	"context"
	"errors"

	"github.com/cocofhu/grasp/plugins/conversation/records/api/attachments"
)

// ArtifactRef selects a file from the current session and optionally a fixed revision.
type ArtifactRef = attachments.FileRef

// ArtifactStore is the subset of the bound service used by the selected tools.
type ArtifactStore interface {
	PinArtifact(ctx context.Context, sessionID, token string, ref ArtifactRef) error
	Save(context.Context, string, string, string, string) (string, error)
	GetRecord(context.Context, string, string) (attachments.Artifact, bool, error)
	ArtifactSession(context.Context, string) (string, bool, error)
	List(context.Context, string) ([]attachments.Info, error)
}

// ArtifactFiles delivers products for a server-selected sandbox and turn.
type ArtifactFiles = attachments.Delivery

// ArtifactTurn resolves the active conversation at the start of a write.
type ArtifactTurn func(context.Context, string) (attachments.Turn, error)

// ArtifactAccess is captured per invocation. File delivery is
// connected after the session transport and the store have been installed.
type ArtifactAccess struct {
	Store       ArtifactStore
	CurrentTurn ArtifactTurn
	Files       ArtifactFiles
}

// Save pins a conversation write to the originating turn. Restricted
// diagnostic scopes have no chat or queue and retain their own namespace.
func (a ArtifactAccess) Save(ctx context.Context, session, name, kind, content string) (string, error) {
	if a.CurrentTurn != nil {
		turn, err := a.CurrentTurn(ctx, session)
		if err != nil || turn.SessionID != session || turn.TurnID == "" {
			return "", errors.New("no active conversation turn")
		}
		ctx = attachments.WithTurn(ctx, turn.TurnID)
	}
	if err := ctx.Err(); err != nil {
		return "", err
	}
	return a.Store.Save(ctx, session, name, kind, content)
}

// DeliveredFile is the transport representation returned by a file tool.
type DeliveredFile = attachments.ArtifactAttachment

var ErrArtifactNotFound = attachments.ErrNotFound

func InferWriteArtifactKind(name string) string {
	return attachments.InferWriteArtifactKind(name)
}

// BinaryAttachment returns a versioned file reference instead of embedding a
// binary body in a text-only tool result.
func BinaryAttachment(item attachments.Artifact) (attachments.Attachment, bool) {
	switch attachments.ArtifactKind(item.Kind) {
	case attachments.ArtifactKindImage, attachments.ArtifactKindVideo, attachments.ArtifactKindAudio, attachments.ArtifactKindPDF, attachments.ArtifactKindFile:
		return attachments.Attachment{ArtifactID: item.ID, Revision: item.Revision, Name: item.Name, Kind: item.Kind, MimeType: item.MimeType, SizeBytes: item.SizeBytes}, true
	default:
		return attachments.Attachment{}, false
	}
}
