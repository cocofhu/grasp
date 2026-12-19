package projects

import (
	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"github.com/cocofhu/grasp/internal/projects/internal/store"
)

// LockSpace guards writes to a workspace baseline inside a short database
// transaction. It never holds a lock during a chat or a Git operation.
func LockSpace(tx *gorm.DB, id string) error {
	return tx.Select("id").Clauses(clause.Locking{Strength: "UPDATE"}).Take(&store.TaskSpace{}, "id = ? AND ready = ? AND removal_id = ?", id, true, "").Error
}
