package api

import (
	"context"

	"github.com/cocofhu/grasp/plugins/conversation/records/api/attachments"
)

// ArtifactStore is the subset of the bound service used by the selected tools.
type ArtifactStore interface {
	Save(context.Context, string, string, string, string) (string, error)
	Get(context.Context, string, string) (string, bool)
	GetRecord(context.Context, string, string) (attachments.Artifact, bool)
	GetByID(context.Context, string) (attachments.Artifact, bool)
	List(context.Context, string) ([]attachments.Info, error)
}

// ArtifactFiles delivers products for a server-selected sandbox and turn.
type ArtifactFiles interface {
	Import(context.Context, string, string, string) (attachments.ArtifactAttachment, error)
	SendFile(context.Context, string, string, string, string) (attachments.ArtifactAttachment, error)
	SendExisting(context.Context, string, string, int, string) (attachments.ArtifactAttachment, error)
}

// ArtifactAccess is captured per invocation. File delivery and preview are
// connected after the session transport and the store have been installed.
type ArtifactAccess struct {
	Store ArtifactStore
	Files ArtifactFiles
	Pin   func(sessionID, name string) error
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
