// Package schema defines the settings table shared by profile, brand and pricing.
package schema

import "time"

const (
	KeySystemName              = "system_name"
	KeySystemDescription       = "system_description"
	KeyUnknownModelDisplayName = "unknown_model_display_name"
	DefaultInstallationName    = "Grasp"
)

// Setting stores one persisted business setting.
type Setting struct {
	Key       string    `gorm:"primaryKey" json:"key"`
	Value     string    `json:"value"`
	CreatedAt time.Time `json:"createdAt"`
	UpdatedAt time.Time `json:"updatedAt"`
}

func Tables() []any { return []any{&Setting{}} }
