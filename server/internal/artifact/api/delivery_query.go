package api

import "context"

// DeliveryRecord describes the turn association of a delivered attachment.
type DeliveryRecord struct {
	TurnID     string
	StateRunID uint
	File       Attachment
}

// RunReads reads unfiltered run metadata and delivery projections for replay.
type RunReads interface {
	RunRecord(ctx context.Context, runID, name string) (Artifact, bool)
	VisitDeliveries(ctx context.Context, runID, nodeID string, iteration int) ([]DeliveryRecord, error)
	TurnDeliveries(ctx context.Context, runID, nodeID, turnID string) ([]Attachment, error)
}

// SoloReads reads delivered attachments for an individual Solo turn.
type SoloReads interface {
	SoloDeliveries(ctx context.Context, sessionID, turnID string) ([]Attachment, error)
}
