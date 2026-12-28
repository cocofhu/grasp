package api

import (
	"context"

	"github.com/cocofhu/grasp/plugins/conversation/records/api/attachments"
)

// ArtifactRef selects a file from the current session and optionally a fixed revision.
type ArtifactRef = attachments.FileRef

// ArtifactStore is the subset of the bound service used by the selected tools.
type ArtifactStore interface {
	PinArtifact(ctx context.Context, sessionID, token string, ref ArtifactRef) error
	CanGetArtifact(context.Context, string, ArtifactRef) error
	DescribeFile(context.Context, ArtifactRef) (attachments.Artifact, error)
	attachments.Files
	ArtifactSession(context.Context, string) (string, bool, error)
	List(context.Context, string) ([]attachments.Info, error)
}

// ArtifactFiles delivers products for a server-selected sandbox and turn.
type ArtifactFiles = attachments.Delivery

// DeliveredFile is the transport representation returned by a file tool.
type DeliveredFile = attachments.ArtifactAttachment

var ErrArtifactNotFound = attachments.ErrNotFound

type Registration = attachments.Registration

// ArtifactReferences resolves a saved handle in the calling chat.
type ArtifactReferences interface {
	AttachedFile(ctx context.Context, sessionID, refID string) (ArtifactRef, error)
}
