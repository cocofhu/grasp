package projects

import (
	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"github.com/cocofhu/grasp/plugins/projects/workspaces/api"
	changesapi "github.com/cocofhu/grasp/plugins/projects/workspaces/api/changes"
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

// ReadyMembers supplies current membership even for an older chat.
func ReadyMembers(db *gorm.DB, id string) ([]changesapi.Repo, error) {
	members, err := ChangeMembers(db, id)
	if err != nil {
		return nil, err
	}
	return readyRepos(members), nil
}

func readyRepos(members []api.Repo) []changesapi.Repo {
	repos := make([]changesapi.Repo, 0, len(members))
	for _, r := range members {
		if r.Ready {
			repos = append(repos, changesapi.Repo{Name: r.Name, RepoDirName: r.RepoDirName, BaseSHA: r.BaseSHA})
		}
	}
	return repos
}
