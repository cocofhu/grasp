package store

import (
	"time"

	"github.com/cocofhu/grasp/plugins/page-harness/embed/api"
)

// EmbedTicket is a one-shot credential placed in the preview page URL
// fragment. Only its hash is stored; redemption sets ConsumedAt.
type EmbedTicket struct {
	ID          uint          `gorm:"primaryKey" json:"-"`
	TicketHash  string        `gorm:"uniqueIndex;size:64;not null" json:"-"`
	Kind        api.EmbedKind `gorm:"size:16;not null" json:"-"`
	SessionID   string        `gorm:"index;size:64;not null" json:"-"`
	Username    string        `gorm:"size:128" json:"-"`
	GraspOrigin string        `gorm:"size:512;not null" json:"-"`
	ExpiresAt   time.Time     `gorm:"index" json:"-"`
	ConsumedAt  *time.Time    `json:"-"`
	CreatedAt   time.Time     `json:"-"`
}

func (EmbedTicket) TableName() string { return "embed_tickets" }

// EmbedSession is the bearer credential the chat drawer holds after redeeming
// an EmbedTicket. Only its hash is stored.
type EmbedSession struct {
	ID        uint          `gorm:"primaryKey" json:"-"`
	TokenHash string        `gorm:"uniqueIndex;size:64;not null" json:"-"`
	Kind      api.EmbedKind `gorm:"size:16;not null" json:"-"`
	SessionID string        `gorm:"index;size:64;not null" json:"-"`
	Username  string        `gorm:"size:128" json:"-"`
	ExpiresAt time.Time     `gorm:"index" json:"-"`
	CreatedAt time.Time     `json:"-"`
}

func (EmbedSession) TableName() string { return "embed_sessions" }
