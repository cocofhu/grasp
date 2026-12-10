package store

import (
	"time"

	previewtypes "github.com/cocofhu/grasp/internal/preview/types"
)

// LiveSession is the durable record of one Live variant session: who asked,
// on which node, and where it stands. The page rebuilds its UI from source
// markers; this row drives the chat card, dedupe and the confirm gate.
type LiveSession struct {
	ID       string                       `gorm:"primaryKey;size:64" json:"sid"`
	RunID    string                       `gorm:"index:idx_live_run_node;size:64;not null" json:"runId"`
	NodeID   string                       `gorm:"index:idx_live_run_node;size:128;not null" json:"nodeId"`
	Owner    string                       `gorm:"size:128" json:"-"`
	Mode     previewtypes.LiveSessionMode `gorm:"size:16" json:"mode"` // replace | insert | steer
	Action   previewtypes.LiveAction      `gorm:"size:32" json:"action,omitempty"`
	Prompt   string                       `json:"prompt,omitempty"`
	Count    int                          `json:"count,omitempty"`
	Selector string                       `json:"selector,omitempty"`
	Summary  string                       `json:"summary,omitempty"` // tag + visible text
	URL      string                       `json:"url,omitempty"`
	State    previewtypes.LiveState       `gorm:"size:16;index" json:"state"`
	File     string                       `json:"file,omitempty"`
	Variants []previewtypes.LiveVariant   `gorm:"serializer:json" json:"variants,omitempty"`
	Selected int                          `json:"selected,omitempty"`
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
