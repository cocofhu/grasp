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
	ShareHandoff HandoffSharing
	Service      Service
	Reads        ConversationReads
	Delivery     Delivery
}

// HandoffSharing joins the authenticated admission transaction. The caller
// holds both session locks and the originating tool grant.
type HandoffSharing func(ctx context.Context, source, chat, target string, refs []FileRef) error
