// Package artifactapi defines the versioned write capability for optional editors.
package artifactapi

import (
	"context"
	"io"

	"github.com/cocofhu/grasp/plugins/conversation/records/api/attachments"
)

// Change must carry an explicit base. Zero creates a new name, while a
// positive revision requires the original ID as well as its exact name.
type Change struct {
	Name         string
	ArtifactID   string
	BaseRevision *int
	Body         io.Reader
}

// Writer owns its transaction. Pass authenticated identities separately from
// the untrusted change. WriteTurn requires a live, host-verified platform call.
type Writer interface {
	Write(ctx context.Context, sessionID, actor string, in Change) (attachments.ArtifactAttachment, error)
	WriteTurn(ctx context.Context, sessionID string, in Change) (attachments.ArtifactAttachment, error)
}
