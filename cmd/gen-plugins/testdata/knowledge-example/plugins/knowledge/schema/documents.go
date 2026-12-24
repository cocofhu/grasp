// Package schema owns the example catalog table.
package schema

type KnowledgeDocument struct {
	ID    uint64 `gorm:"primaryKey"`
	Title string `gorm:"size:120;not null;uniqueIndex"`
}

func Tables() []any { return []any{&KnowledgeDocument{}} }
