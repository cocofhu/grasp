package api

import (
	"context"
	"time"
)

// EmbedKind identifies the scope of an embed ticket or drawer session.
//
//grasp:enum
type EmbedKind string

const (
	EmbedSession    EmbedKind = "session"
	EmbedShare      EmbedKind = "share"
	EmbedSolo       EmbedKind = "solo"
	EmbedAppPreview EmbedKind = "app-preview"
)

// EmbedClaims describes the scope carried by a ticket or a drawer session.
type EmbedClaims struct {
	Kind           EmbedKind `json:"kind"`
	RunID          string    `json:"runId"`
	NodeID         string    `json:"nodeId"`
	Username       string    `json:"username,omitempty"`
	ShareTokenHash string    `json:"shareTokenHash,omitempty"`
	Lane           string    `json:"lane,omitempty"`
	GraspOrigin    string    `json:"graspOrigin,omitempty"`
	ExpiresAt      time.Time `json:"expiresAt"`
}

// Embedding issues and resolves preview drawer tickets and sessions.
type Embedding interface {
	IssueTicket(ctx context.Context, claims EmbedClaims) (string, time.Time, error)
	PeekTicket(ctx context.Context, ticket string) (*EmbedClaims, bool)
	ExchangeTicket(ctx context.Context, ticket string) (*EmbedClaims, string, time.Time, error)
	LookupSession(ctx context.Context, token string) (*EmbedClaims, bool)
	InvalidateShare(ctx context.Context, tokenHashes ...string)
}
