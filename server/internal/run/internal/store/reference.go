package store

import (
	"time"

	"github.com/cocofhu/grasp/internal/models"
)

// RunReference is an @ reference pinned on a workflow run turn, with its
// sender. It is the only authority read_reference accepts outside Solo.
type RunReference struct {
	ID        string `gorm:"primaryKey"`
	RunID     string `gorm:"index"`
	NodeID    string
	UserID    string
	Kind      models.ReferenceKind
	Target    string
	Title     string
	Anchor    string
	CreatedAt time.Time
}
