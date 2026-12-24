package attachments

import (
	"context"
	"io"
)

type DeliveryOptions struct {
	Open        func(context.Context, string, string) (io.ReadCloser, string, error)
	Commit      DeliveryCommitter
	CurrentTurn func(context.Context, string) (Turn, error)
	Published   func(Turn, ArtifactAttachment)
}

// Workspace is a single authorized snapshot. Callers resolve it afresh for
// each operation, so a restarted sandbox never inherits a previous binding.
type Workspace struct {
	SessionID, WorkDir string
	Reader             func(context.Context) (func(context.Context, string) (io.ReadCloser, error), error)
	Pin                func(context.Context, string) error
}

type WorkspaceLookup func(context.Context, string) (Workspace, bool)

// WorkspaceFiles holds the selected provider's bound functions. A product
// without that provider has no interface method wrappers to link.
type WorkspaceFiles struct {
	OpenArtifactSource      func(context.Context, string, string) (io.ReadCloser, string, error)
	PinConversationArtifact func(context.Context, string, string) error
}

type Capabilities struct {
	BindWorkspace func(WorkspaceLookup) WorkspaceFiles
	UploadScript  string
	Service       Service
	Reads         ConversationReads
	Delivery      func(DeliveryOptions) Delivery
}
