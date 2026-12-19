package store

import "time"

// InstallationRowID is the ID of the persistent installation singleton.
const InstallationRowID = 1

// Installation is the persistent identity and first-run state of a Grasp database.
type Installation struct {
	ID              uint   `gorm:"primaryKey;autoIncrement:false"`
	Identity        string `gorm:"size:32;not null"`
	InitializedAt   *time.Time
	SetupCodeHash   string `gorm:"size:64;not null;default:''"`
	SetupExpiresAt  *time.Time
	AccountRevision uint64 `gorm:"not null;default:0"`
}

func (Installation) TableName() string { return "installations" }

// Account is an installation identity. Username is immutable, including when disabled.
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
