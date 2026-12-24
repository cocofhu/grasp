// Package schema defines the notification tables for a fresh installation.
package schema

import (
	"time"
)

// NotificationRead records that a user has marked one completed session as read.
// Restarts orders runs. ReadAt orders completions within a run.
type NotificationRead struct {
	ID        uint      `gorm:"primaryKey" json:"-"`
	Username  string    `gorm:"size:191;not null;uniqueIndex:idx_notif_read_user_session" json:"username"`
	SessionID string    `gorm:"size:191;not null;uniqueIndex:idx_notif_read_user_session" json:"sessionId"`
	Restarts  int       `gorm:"not null;default:0" json:"-"`
	ReadAt    time.Time `json:"readAt"`
}

func (NotificationRead) TableName() string {
	return "notification_reads"
}

// NotificationBaseline is the per-user enable time. Sessions that ended at or before
// EnabledAt are history (always read) without a notification_reads row.
// Written once on first server sight; never updated.
type NotificationBaseline struct {
	Username  string    `gorm:"primaryKey;size:191" json:"username"`
	EnabledAt time.Time `json:"enabledAt"`
	CreatedAt time.Time `json:"createdAt"`
}

func (NotificationBaseline) TableName() string {
	return "notification_baselines"
}

func Tables() []any { return []any{&NotificationRead{}, &NotificationBaseline{}} }
