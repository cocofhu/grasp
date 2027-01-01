// Package schema defines the turnqueue tables for a fresh installation.
package schema

import (
	"time"
)

// ChatPendingTurn is one accepted chat turn that has not finished yet: a FIFO
// waiter or the active turn of a session. Position records delivery order.
// Moving a turn never changes its payload or original enqueue time.
type ChatPendingTurn struct {
	ID string `gorm:"primaryKey;size:191"`

	SessionID string `gorm:"size:191;not null;index:idx_chat_pending_session;index:idx_chat_pending_head,priority:4"`
	Position  int    `gorm:"index:idx_chat_pending_head,priority:2"`
	// Started marks the active turn. Its payload determines whether recovery
	// can resume preparation or must observe an existing operation.
	Started bool `gorm:"index:idx_chat_pending_head,priority:3"`
	// ActivationClaim is projected from a matching started payload during
	// publication. Writers can check it under a SQL lock without fetching S3.
	ActivationClaim  string `gorm:"size:64;not null"`
	ActivationDigest string `gorm:"size:64;not null"`
	// PayloadRef is the content reference projected by ReadQueue. It lets
	// peer observers see delivery changes without loading the file.
	PayloadRef string `gorm:"->;-:migration;column:payload_ref" json:"-"`
	Payload    []byte `gorm:"serializer:filebytes;type:text"`
	CreatedAt  time.Time
	TenantID   string `gorm:"primaryKey;size:32;not null;<-:create;index:idx_chat_pending_head,priority:1" json:"-"`
}

// ChatReceipt survives changes to the FIFO, including completion and cancellation.
// Only the content digest is retained, never a second copy of attachments.
type ChatReceipt struct {
	SessionID string `gorm:"primaryKey;size:191"`
	RequestID string `gorm:"primaryKey;size:64"`
	TurnID    string `gorm:"size:191;not null"`
	Digest    string `gorm:"size:64;not null"`
	// The original steer result outlives the queue item.
	SteerOutcome string `gorm:"size:16;not null;default:''"`
	CreatedAt    time.Time
	TenantID     string `gorm:"primaryKey;size:32;not null;<-:create" json:"-"`
}

// ChatQueueEdit forwards an edit to a specific activation. A stop retains
// its turn and control IDs and original outcome as a session receipt.
type ChatQueueEdit struct {
	ID        string `gorm:"primaryKey;size:64"`
	SessionID string `gorm:"size:191;not null;index"`
	Claim     string `gorm:"size:64;not null;index"`
	Action    int
	ItemIDs   []string `gorm:"serializer:json;type:text"`
	ExpiresAt int64    `gorm:"index"`
	Taken     bool
	Done      bool
	ErrorCode string `gorm:"size:64;not null;default:''"`
	// Outcome stores the original edit result, independent of the FIFO.
	Outcome  string `gorm:"column:steer_outcome;size:16"`
	TenantID string `gorm:"primaryKey;size:32;not null;<-:create" json:"-"`
}

// ChatExecution keeps the last issued epoch even while a session is idle.
// A null claim retires the owner without allowing an old epoch to recur.
type ChatExecution struct {
	// ActionState survives a lease change. ReviewID is set only when the
	// operation retires with missing receipts and freezes its exact FIFO.
	// Leave the string unsized for PostgreSQL text and MySQL longtext.
	// One checkpoint can contain multiple full business receipts.
	ActionState   string
	ReviewID      string `gorm:"size:191;not null"`
	PlatformGrant `gorm:"embedded" json:"-"`
	Cursor        int64   `gorm:"not null"`
	SessionID     string  `gorm:"primaryKey;size:191"`
	Epoch         int64   `gorm:"not null"`
	Claim         *string `gorm:"size:64;uniqueIndex"`
	TurnID        string  `gorm:"size:191;not null"`
	ExpiresAt     int64   `gorm:"not null;index"`
	TenantID      string  `gorm:"primaryKey;size:32;not null;<-:create" json:"-"`
}

// ChatStreamFrame stores one transient, ordered event. Completion compacts
// the active replay into a terminal notification. History lives in messages.
type ChatStreamFrame struct {
	SessionID string `gorm:"primaryKey;size:191"`
	Cursor    int64  `gorm:"primaryKey;autoIncrement:false"`
	Kind      int    `gorm:"not null"`
	Body      []byte `gorm:"not null"`
	TenantID  string `gorm:"primaryKey;size:32;not null;<-:create" json:"-"`
}

// ChatCapacity provides the tenant row locked by activations and renewals.
// The existing NOT NULL column is unused. Limits come from live configuration.
type ChatCapacity struct {
	TenantID           string `gorm:"primaryKey;size:32;not null;<-:create" json:"-"`
	MaxConcurrentTurns int    `gorm:"not null"`
}

// ChatReservation is a renewable, independent hold for a single submission
// attempt. A transfer owns an isolated payload archive with the same ID.
type ChatReservation struct {
	ID         string `gorm:"primaryKey;size:36"`
	RequestKey string `gorm:"size:64;not null;index"`
	Transfer   bool   `gorm:"not null"`
	PayloadRef string `gorm:"type:text"`
	ExpiresAt  int64  `gorm:"not null;index"`
	TenantID   string `gorm:"primaryKey;size:32;not null;<-:create" json:"-"`
}

func Tables() []any {
	return []any{&ChatCapacity{}, &ChatReservation{}, &ChatExecution{}, &ChatStreamFrame{}, &ChatPendingTurn{}, &ChatReceipt{}, &ChatQueueEdit{}}
}
