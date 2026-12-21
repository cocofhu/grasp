// Package schema defines the turnqueue tables for a fresh installation.
package schema

import (
	"time"
)

// ChatPendingTurn is one accepted chat turn that has not finished yet: a FIFO
// waiter or the active turn of a session. Rows are
// rewritten whenever the FIFO changes so a restarted server can put waiters
// back in order instead of dropping them.
type ChatPendingTurn struct {
	ID string `gorm:"primaryKey;size:191"`

	SessionID string `gorm:"size:191;not null;index:idx_chat_pending_session"`
	Position  int
	// Started marks the active turn. Its payload determines whether recovery
	// can resume preparation or must observe an existing operation.
	Started   bool
	Payload   []byte `gorm:"serializer:filebytes;type:text"`
	CreatedAt time.Time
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
}

func Tables() []any { return []any{&ChatPendingTurn{}, &ChatReceipt{}} }
