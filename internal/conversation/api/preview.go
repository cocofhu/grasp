package api

import "context"

// PreviewSessions exposes the current chat and conditional pin updates.
type PreviewSessions interface {
	ChatBinding(context.Context, string) (ChatBinding, error)
	PinPreview(context.Context, ChatBinding, string) error
}
