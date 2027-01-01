package store

import "time"

// Account usernames are immutable, including when disabled.
type Account struct {
	Username     string    `gorm:"size:32;primaryKey" json:"username"`
	PasswordHash string    `gorm:"size:60;not null" json:"-"`
	IsAdmin      bool      `gorm:"not null" json:"is_admin"`
	Disabled     bool      `gorm:"not null" json:"disabled"`
	Version      uint64    `gorm:"not null;default:1" json:"-"`
	CreatedAt    time.Time `json:"created_at"`
	UpdatedAt    time.Time `json:"updated_at"`
}

func (Account) TableName() string { return "accounts" }
