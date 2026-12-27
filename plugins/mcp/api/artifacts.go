package api

import (
	"context"

	"github.com/cocofhu/grasp/plugins/conversation/records/api/attachments"
)

// ArtifactRef selects a file from the current session and optionally a fixed revision.
type ArtifactRef = attachments.FileRef

// ArtifactStore is the subset of the bound service used by the selected tools.
type ArtifactStore interface {
	ShareArtifact(ctx context.Context, sessionID, token, target string, ref ArtifactRef, revoke bool) error
	OpenSessionFile(ctx context.Context, sessionID string, ref ArtifactRef) (attachments.File, error)
	PinArtifact(ctx context.Context, sessionID, token string, ref ArtifactRef) error
	GetRecord(context.Context, string, string) (attachments.Artifact, bool, error)
	ArtifactSession(context.Context, string) (string, bool, error)
	List(context.Context, string) ([]attachments.Info, error)
}

// ArtifactFiles delivers products for a server-selected sandbox and turn.
type ArtifactFiles = attachments.Delivery

// DeliveredFile is the transport representation returned by a file tool.
type DeliveredFile = attachments.ArtifactAttachment

var ErrArtifactNotFound = attachments.ErrNotFound

type Registration = attachments.Registration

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
