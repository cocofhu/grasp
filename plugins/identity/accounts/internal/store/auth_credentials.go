package store

import "time"

// Session is a server-side login session bound to an account revision.
type Session struct {
	ID             string    `gorm:"size:64;primaryKey" json:"-"` // Digest of the bearer token.
	Username       string    `gorm:"size:32;not null;index" json:"username"`
	AccountVersion uint64    `gorm:"not null" json:"-"`
	ExpiresAt      time.Time `gorm:"not null;index" json:"expiresAt"`
	CreatedAt      time.Time `json:"createdAt"`
	TenantID       string    `gorm:"primaryKey;size:32;not null;<-:create" json:"-"`
}

func (Session) TableName() string { return "sessions" }
