package api

import "context"

// SoloReads reads delivered attachments for an individual Solo turn.
type SoloReads interface {
	SoloDeliveries(ctx context.Context, sessionID, turnID string) ([]Attachment, error)
}
