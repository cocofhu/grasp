package store

import "time"

type liveVariant struct {
	N     int    `json:"n"`
	Label string `json:"label,omitempty"`
}

// LiveSession preserves the existing table for historical records.
type LiveSession struct {
	ID       string        `gorm:"primaryKey;size:64" json:"sid"`
	RunID    string        `gorm:"index:idx_live_run_node;size:64;not null" json:"runId"`
	NodeID   string        `gorm:"index:idx_live_run_node;size:128;not null" json:"nodeId"`
	Owner    string        `gorm:"size:128" json:"-"`
	Mode     string        `gorm:"size:16" json:"mode"` // replace | insert | steer
	Action   string        `gorm:"size:32" json:"action,omitempty"`
	Prompt   string        `json:"prompt,omitempty"`
	Count    int           `json:"count,omitempty"`
	Selector string        `json:"selector,omitempty"`
	Summary  string        `json:"summary,omitempty"` // tag + visible text
	URL      string        `json:"url,omitempty"`
	State    string        `gorm:"size:16;index" json:"state"`
	File     string        `json:"file,omitempty"`
	Variants []liveVariant `gorm:"serializer:json" json:"variants,omitempty"`
	Selected int           `json:"selected,omitempty"`
	// FinalParams is the immutable parameter snapshot used for adoption.
	FinalParams map[string]any `gorm:"serializer:json" json:"-"`
	RetryAccept bool           `json:"retryAccept,omitempty"`
	// MountAutoReported caps page-detected mount_failed at one per attempt:
	// every open preview tab and reload would otherwise report again after
	// each agent "ready", looping without the person doing anything.
	MountAutoReported bool      `json:"mountAutoReported,omitempty"`
	Error             string    `json:"error,omitempty"`
	CreatedAt         time.Time `json:"createdAt"`
	UpdatedAt         time.Time `json:"updatedAt"`
}
