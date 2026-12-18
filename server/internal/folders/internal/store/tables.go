// Package store owns persistence for folders and task workspaces.
package store

import (
	"time"

	"gorm.io/gorm"

	"github.com/cocofhu/grasp/internal/folders/api"
	"github.com/cocofhu/grasp/internal/repository"
)

// Folder freezes base clone identities, including repositories added to
// descendants later. Credentials are always resolved from the project catalog.
type Folder struct {
	SetupScripts   map[string]string        `gorm:"serializer:json"`
	ID             string                   `gorm:"primaryKey;size:36"`
	Owner          string                   `gorm:"size:191;not null;uniqueIndex:folder_request"`
	RequestID      string                   `gorm:"size:36;not null;uniqueIndex:folder_request"`
	Digest         string                   `gorm:"size:64;not null"`
	Name           string                   `gorm:"size:160;not null"`
	Personal       bool                     `gorm:"not null"`
	DefaultSpaceID string                   `gorm:"size:36;not null"`
	Repos          []repository.SessionRepo `gorm:"serializer:json;not null"`
	Revision       int64                    `gorm:"not null"`
	CreatedAt      time.Time
	UpdatedAt      time.Time
}

// TaskSpace contains no sandbox path. ParentID establishes UI lineage only.
// Repos records progress after every checkout so retry never resets its peers.
type TaskSpace struct {
	Hidden bool `gorm:"not null;default:false"`
	// RemovalID pins the exact workspaces and choices across interrupted cleanup.
	RemovalID string `gorm:"size:64;not null;default:''"`
	// A tombstone reserves the create request key after removal.
	DeletedAt gorm.DeletedAt
	ID        string     `gorm:"primaryKey;size:36"`
	FolderID  string     `gorm:"size:36;not null;uniqueIndex:space_request"`
	RequestID string     `gorm:"size:36;not null;uniqueIndex:space_request"`
	Digest    string     `gorm:"size:64;not null"`
	ParentID  string     `gorm:"size:36;not null"`
	Name      string     `gorm:"size:160;not null"`
	Ready     bool       `gorm:"not null"`
	Repos     []api.Repo `gorm:"serializer:json;not null"`
	Revision  int64      `gorm:"not null"`
	CreatedAt time.Time
	UpdatedAt time.Time
}
