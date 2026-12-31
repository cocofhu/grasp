// Package schema owns the current immutable Agent catalog references.
package schema

// CatalogHead advances only when a writer publishes against the exact revision
// it checked out.
type CatalogHead struct {
	Name     string `gorm:"primaryKey;size:32"`
	TenantID string `gorm:"primaryKey;size:32;not null;<-:create" json:"-"`
	Revision int64  `gorm:"not null"`
	Payload  string `gorm:"type:text;not null"`
}

func Tables() []any { return []any{&CatalogHead{}} }
