package models

import "time"

// ChatPendingTurn is one accepted chat turn that has not finished yet: a FIFO
// waiter or the active turn of a Solo or workflow dialogue session. Rows are
// rewritten whenever the FIFO changes so a restarted server can put waiters
// back in order instead of dropping them.
type ChatPendingTurn struct {
	ID         string `gorm:"primaryKey;size:191"`
	Surface    string `gorm:"size:64;index:idx_chat_pending_session,priority:1"`
	SessionKey string `gorm:"size:191;index:idx_chat_pending_session,priority:2"`
	Position   int
	// Started marks the active turn. Its human message may already be in the
	// transcript, so a restart settles it instead of running it again.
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
	CreatedAt time.Time
}
