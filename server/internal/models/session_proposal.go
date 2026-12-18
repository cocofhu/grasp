package models

import "time"

//grasp:enum
type ProposalKind string

const (
	ProposalUnspecified ProposalKind = ""
	ProposalWorkspace   ProposalKind = "workspace_create"
	ProposalHandoff     ProposalKind = "agent_handoff"
)

//grasp:enum
type ProposalState string

const (
	ProposalPending   ProposalState = "pending"
	ProposalAccepted  ProposalState = "accepted"
	ProposalCancelled ProposalState = "cancelled"
	ProposalExpired   ProposalState = "expired"
)

// SessionProposal stores a visible suggestion, never an executable message.
// Claim freezes the reviewed input before any external effect. Retrying after
// a lost response reuses the proposal ID for both workspace and chat creation.
type SessionProposal struct {
	ID              string `gorm:"primaryKey;size:64"`
	SessionID       string `gorm:"index;size:191"`
	ChatID          string
	Kind            ProposalKind
	State           ProposalState
	FromAgent       bool
	Digest          string
	Payload         string `gorm:"type:text"`
	Claim           string `gorm:"type:text"`
	SpaceID         string
	TargetSessionID string
	CreatedAt       time.Time
	ExpiresAt       time.Time
	Version         int
}
