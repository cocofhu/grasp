package api

import (
	"context"
	"time"
)

type Nonces interface {
	Issue(ctx context.Context, tokenHash string) (string, error)
	Consume(ctx context.Context, tokenHash, nonce string) bool
}

// PreviewPurpose identifies the endpoint a preview ticket authorizes.
//
//grasp:enum
type PreviewPurpose string

const (
	PurposeUnset PreviewPurpose = ""
	PurposeVNC   PreviewPurpose = "vnc"
	PurposeAPI   PreviewPurpose = "api"
)

type PreviewTicket struct {
	TokenHash string         `json:"tokenHash"`
	RunID     string         `json:"runId"`
	NodeID    string         `json:"nodeId"`
	Port      int            `json:"port"`
	Purpose   PreviewPurpose `json:"purpose"`
	ExpiresAt time.Time      `json:"expiresAt"`
}

type Tickets interface {
	Issue(ctx context.Context, tokenHash, runID, nodeID string, port int, purpose PreviewPurpose) (string, time.Time, error)
	Lookup(ctx context.Context, ticket string) (*PreviewTicket, bool)
	Refresh(ctx context.Context, ticket, tokenHash string) bool
	InvalidateByTokenHash(ctx context.Context, tokenHash string)
}
