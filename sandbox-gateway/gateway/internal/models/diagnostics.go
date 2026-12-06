package models

import "time"

// DiagnosticEvent is a control-plane observation. It carries no driver error
// text, request bodies, credentials or environment values.
type DiagnosticEvent struct {
	ID        uint64    `gorm:"primaryKey;autoIncrement;index:idx_diag_sandbox,priority:2" json:"id"`
	SandboxID string    `gorm:"size:191;index:idx_diag_sandbox,priority:1" json:"-"`
	At        time.Time `gorm:"index" json:"at"`
	Kind      string    `gorm:"size:64" json:"kind"`
	RequestID string    `gorm:"size:64" json:"requestId,omitempty"`
	From      string    `gorm:"size:32" json:"from,omitempty"`
	To        string    `gorm:"size:32" json:"to,omitempty"`
	Instance  string    `gorm:"size:191" json:"providerInstance,omitempty"`
}

// DiagnosticWatermark records actual deletions. An ID gap in the global
// sequence alone says nothing about expiration for a particular sandbox.
type DiagnosticWatermark struct {
	SandboxID string `gorm:"size:191;primaryKey"`
	Through   uint64
	UpdatedAt time.Time `gorm:"index"`
}
