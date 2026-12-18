package models

import (
	"time"
)

// ArtifactAttachment pins the exact delivered revision. It contains no storage
// path or bytes and is safe to keep on a message and return to an authorized UI.
type ArtifactAttachment struct {
	ArtifactID string       `json:"artifactId"`
	Revision   int          `json:"revision"`
	Name       string       `json:"name"`
	Kind       ArtifactKind `json:"kind"`
	MimeType   string       `json:"mimeType,omitempty"`
	SizeBytes  int          `json:"sizeBytes"`
	Caption    string       `json:"caption,omitempty"`
}

type ArtifactDelivery struct {
	ID                 string `gorm:"primaryKey;size:80" json:"id"`
	RunID              string `gorm:"index:idx_delivery_turn,priority:1;size:64" json:"-"`
	NodeID             string `gorm:"index:idx_delivery_turn,priority:2;size:128" json:"-"`
	TurnID             string `gorm:"index:idx_delivery_turn,priority:3;size:191" json:"-"`
	SessionID          string `gorm:"index;size:191" json:"-"`
	ArtifactAttachment `gorm:"embedded"`
	CreatedAt          time.Time `json:"createdAt"`
}
