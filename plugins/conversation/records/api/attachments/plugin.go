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
	Service  Service
	Reads    ConversationReads
	Delivery Delivery
}
