// Package store owns persistence for projects and task workspaces.
package store

import (
	"time"

	"gorm.io/gorm"

	"github.com/cocofhu/grasp/plugins/projects/repositories/api/reporef"
	"github.com/cocofhu/grasp/plugins/projects/workspaces/api"
	workspaceapi "github.com/cocofhu/grasp/plugins/projects/workspaces/api/workspace"
)

// DefaultRequest identifies the project baseline.
const DefaultRequest = "root"

// Project freezes base clone identities, including repositories added to
// task workspaces later. Credentials are always resolved from the repository catalog.
type Project struct {
	Icon *api.ProjectIcon `gorm:"serializer:filejson"`
	// GitCatalogUntil serializes publication, never cloning or setup.
	GitCatalogUntil int64                 `gorm:"not null;default:0"`
	SetupScripts    map[string]string     `gorm:"serializer:json"`
	ID              string                `gorm:"primaryKey;size:36"`
	Owner           string                `gorm:"size:191;not null;uniqueIndex:project_request"`
	RequestID       string                `gorm:"size:36;not null;uniqueIndex:project_request"`
	Digest          string                `gorm:"size:64;not null"`
	Name            string                `gorm:"size:160;not null"`
	DefaultSpaceID  string                `gorm:"size:36;not null"`
	Repos           []reporef.SessionRepo `gorm:"serializer:json;not null"`
	Revision        int64                 `gorm:"not null"`
	CreatedAt       time.Time
	UpdatedAt       time.Time
}

// TaskSpace belongs to a task. SourceSpaceID pins the checkout origin independently of task membership.
// Repos records progress after every checkout so retry never resets its peers.
type TaskSpace struct {
	// QueuedScripts pins each command until its worker claims the attempt.
	QueuedScripts map[string]string `gorm:"serializer:json" json:"-"`
	// Only this member may need credentials before its checkout is confirmed.
	CheckoutRepoID string `gorm:"size:191;not null;default:''"`
	// CheckoutUntil bounds a checkout reservation after a controller crash.
	CheckoutUntil int64                      `gorm:"not null;default:0"`
	TaskID        string                     `gorm:"size:36;not null;index"`
	Kind          workspaceapi.WorkspaceKind `gorm:"size:16;not null"`
	// RemovalID pins the exact workspaces and choices across interrupted cleanup.
	RemovalID string `gorm:"size:64;not null;default:''"`
	// A tombstone reserves the create request key after removal.
	DeletedAt     gorm.DeletedAt
	ID            string     `gorm:"primaryKey;size:36"`
	ProjectID     string     `gorm:"size:36;not null;uniqueIndex:space_request"`
	RequestID     string     `gorm:"size:36;not null;uniqueIndex:space_request"`
	Digest        string     `gorm:"size:64;not null"`
	SourceSpaceID string     `gorm:"size:36;not null"`
	Name          string     `gorm:"size:160;not null"`
	Ready         bool       `gorm:"not null"`
	Repos         []api.Repo `gorm:"serializer:json;not null"`
	Revision      int64      `gorm:"not null"`
	CreatedAt     time.Time
	UpdatedAt     time.Time
}
