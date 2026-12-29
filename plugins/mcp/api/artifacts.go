package api

import (
	"context"

	"github.com/cocofhu/grasp/plugins/conversation/records/api/attachments"
)

// ArtifactRef selects a file and, for shared reads or grants, a mandatory revision.
type ArtifactRef = attachments.FileRef

// ArtifactQuery and ArtifactInfo expose the session catalog at the MCP boundary.
type ArtifactQuery = attachments.SessionQuery
type ArtifactSourceFilter = attachments.ArtifactSourceFilter
type ArtifactInfo = attachments.Info

var ErrInvalidArtifactQuery = attachments.ErrInvalidQuery

// ArtifactStore is the subset of the bound service used by the selected tools.
type ArtifactStore interface {
	PinArtifact(ctx context.Context, sessionID, token string, ref ArtifactRef) error
	CanGetArtifact(ctx context.Context, sessionID string, ref ArtifactRef, byReference bool) error
	ReadablePage(ctx context.Context, sessionID string, query ArtifactQuery) ([]attachments.Artifact, string, error)
	DescribeFile(context.Context, ArtifactRef) (attachments.Artifact, error)
	attachments.Files
	ArtifactSession(context.Context, string) (string, bool, error)
	LocalArtifact(context.Context, string, string) (bool, error)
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
