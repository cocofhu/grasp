package api

import (
	"context"

	"github.com/cocofhu/grasp/plugins/conversation/records/api/attachments"
)

// ArtifactPins fences a pin against the chat that authorized the tool call.
type ArtifactPins interface {
	ChatBinding(ctx context.Context, id string) (ChatBinding, error)
	SaveArtifactPin(ctx context.Context, chat ChatBinding, ref attachments.FileRef) error
}

// SandboxResources identifies the namespace of a Conversation's artifacts and preview.
type SandboxResources struct {
	SessionID       string
	Running         bool
	PreviewArtifact *attachments.FileRef
}
