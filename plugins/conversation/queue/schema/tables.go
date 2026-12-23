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

	SessionID string `gorm:"size:191;not null;index:idx_chat_pending_session"`
	Position  int
	// Started marks the active turn. Its payload determines whether recovery
	// can resume preparation or must observe an existing operation.
	Started bool
	// PayloadRef is the content reference projected by ReadQueue. It lets
	// peer observers see delivery changes without loading the file.
	PayloadRef string `gorm:"->;-:migration;column:payload_ref" json:"-"`
	Payload    []byte `gorm:"serializer:filebytes;type:text"`
	CreatedAt  time.Time
	TenantID   string `gorm:"primaryKey;size:32;not null;<-:create" json:"-"`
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

// ChatQueueEdit forwards an edit to a specific activation. Only queue IDs
// are exchanged. The FIFO and receipts remain the durable execution record.
type ChatQueueEdit struct {
	ID           string `gorm:"primaryKey;size:64"`
	SessionID    string `gorm:"size:191;not null;index"`
	Claim        string `gorm:"size:64;not null;index"`
	Action       int
	ItemIDs      []string `gorm:"serializer:json;type:text"`
	ExpiresAt    int64    `gorm:"index"`
	Taken        bool
	Done         bool
	ErrorCode    string `gorm:"size:64;not null;default:''"`
	SteerOutcome string `gorm:"size:16"`
	TenantID     string `gorm:"primaryKey;size:32;not null;<-:create" json:"-"`
}

// ChatExecution keeps the last issued epoch even while a session is idle.
// A null claim retires the owner without allowing an old epoch to recur.
type ChatExecution struct {
	Cursor    int64   `gorm:"not null"`
	SessionID string  `gorm:"primaryKey;size:191"`
	Epoch     int64   `gorm:"not null"`
	Claim     *string `gorm:"size:64;uniqueIndex"`
	TurnID    string  `gorm:"size:191;not null"`
	ExpiresAt int64   `gorm:"not null;index"`
	TenantID  string  `gorm:"primaryKey;size:32;not null;<-:create" json:"-"`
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

// ChatCapacity pins the tenant-wide policy shared by every controller.
// Active executions themselves reserve slots, so recovery needs no counter.
type ChatCapacity struct {
	TenantID           string `gorm:"primaryKey;size:32;not null;<-:create" json:"-"`
	MaxConcurrentTurns int    `gorm:"not null"`
}

func Tables() []any {
	return []any{&ChatCapacity{}, &ChatExecution{}, &ChatStreamFrame{}, &ChatPendingTurn{}, &ChatReceipt{}, &ChatQueueEdit{}}
}
