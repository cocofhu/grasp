package attachments

import (
	"context"
	"io"
)

type DeliveryOptions struct {
	Open        func(context.Context, string, string) (io.ReadCloser, string, error)
	Commit      DeliveryCommitter
	CurrentTurn func(string) (Turn, error)
	Published   func(Turn, ArtifactAttachment)
}

type Capabilities struct {
	UploadScript string
	Service      Service
	Reads        ConversationReads
	Delivery     func(DeliveryOptions) Delivery
}
