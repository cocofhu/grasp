// Package schema defines the installation tables for a fresh installation.
package schema

import (
	"time"
)

// InstallationProfile stores installation-wide settings.
type InstallationProfile struct {
	ID          string `gorm:"primaryKey" json:"-"`
	Name        string `gorm:"size:191" json:"name"`
	Description string `json:"description"`
	// UnknownModelDisplayName is an optional installation-level display alias for the
	// unassigned token bucket. Empty means use the default label. Does not
	// change persisted UsageByModel keys or merge with real model buckets.
	UnknownModelDisplayName string    `json:"unknownModelDisplayName,omitempty"`
	CreatedAt               time.Time `json:"createdAt"`
	UpdatedAt               time.Time `json:"updatedAt"`
}

// Setting is a single UI-editable platform knob (key/value), forming a DB
// override layer above the read-only config file. Value is a JSON-encoded
// scalar so ints/bools/strings share one table. Only a small fixed set of keys
// is used (platform scheduling params); see installation.SettingsService.
type Setting struct {
	Key       string    `gorm:"primaryKey" json:"key"`
	Value     string    `json:"value"`
	UpdatedAt time.Time `json:"updatedAt"`
}

// InstallationID is the primary key of the singleton installation row.
const InstallationID = "default"

// DefaultInstallationName is the display name of a new installation.
const DefaultInstallationName = "Grasp"

func ProfileTables() []any  { return []any{&InstallationProfile{}} }
func SettingsTables() []any { return []any{&Setting{}} }
