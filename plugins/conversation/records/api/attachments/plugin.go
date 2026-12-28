package attachments

import (
	"context"
)

type DeliveryOptions struct {
	Replies       DeliveryReplies
	CurrentTurn   func(context.Context, string) (Turn, error)
	NotifySession func(string)
}

type Capabilities struct {
	ShareHandoff HandoffSharing
	Service      Service
	Reads        ConversationReads
	Delivery     Delivery
}

// HandoffSharing joins the authenticated admission transaction. The caller
// holds both session locks and the originating tool grant.
type HandoffSharing func(ctx context.Context, source, chat, target string, refs []FileRef) error
