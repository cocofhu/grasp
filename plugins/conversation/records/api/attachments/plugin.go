package attachments

import (
	"context"
	"io"
)

type DeliveryOptions struct {
	Open          ArtifactSource
	Replies       DeliveryReplies
	CurrentTurn   func(context.Context, string) (Turn, error)
	NotifySession func(string)
}

// Workspace is a single authorized snapshot. Callers resolve it afresh for
// each operation, so a restarted sandbox never inherits a previous binding.
type Workspace struct {
	SessionID, WorkDir string
	Reader             func(context.Context) (func(context.Context, string) (io.ReadCloser, error), error)
}

type WorkspaceLookup func(context.Context, string) (Workspace, bool)

type ArtifactSource func(context.Context, string, string) (io.ReadCloser, string, error)

type Capabilities struct {
	BindWorkspace func(WorkspaceLookup) ArtifactSource
	UploadScript  string
	Service       Service
	Reads         ConversationReads
	Delivery      func(DeliveryOptions) Delivery
}
