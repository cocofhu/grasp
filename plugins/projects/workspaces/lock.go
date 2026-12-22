package projects

import (
	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"github.com/cocofhu/grasp/plugins/projects/workspaces/api"
	"github.com/cocofhu/grasp/plugins/projects/workspaces/internal/store"
)

// LockSpace guards writes to a workspace baseline inside a short database
// transaction. It never holds a lock during a chat or a Git operation.
func LockSpace(tx *gorm.DB, id string) error {
	return tx.Select("id").Clauses(clause.Locking{Strength: "UPDATE"}).Take(&store.TaskSpace{}, "id = ? AND ready = ? AND removal_id = ?", id, true, "").Error
}

// ChangeMembers reads checkout receipts, including the immutable starting
// commit recorded in the same write that made each member available.
func ChangeMembers(db *gorm.DB, id string) ([]api.Repo, error) {
	var t store.TaskSpace
	err := db.Select("repos").Take(&t, "id = ? AND ready = ? AND removal_id = ?", id, true, "").Error
	return t.Repos, err
}
