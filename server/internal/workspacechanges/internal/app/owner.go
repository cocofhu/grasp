package app

import (
	"context"
	"net/http"

	"github.com/cocofhu/grasp/internal/apperr"
	"github.com/cocofhu/grasp/internal/database"
	"github.com/cocofhu/grasp/internal/workspacechanges/api"
	"gorm.io/gorm"
)

// Owners reads the Run setting and takes the owning row's lock on the given transaction.
type Owners struct {
	RunEnabled func(ctx context.Context, id string) (bool, error)
	LockRun    func(tx *gorm.DB, id string) error
	LockSolo   func(tx *gorm.DB, id string) error
}

func (o Owners) lock(tx *gorm.DB, kind api.OwnerKind, id string) error {
	if kind == api.SoloOwner {
		return o.LockSolo(tx, id)
	}
	return o.LockRun(tx, id)
}

type deletion struct {
	tx   database.Handle
	lock func(*gorm.DB, string) error
}

func Deletion(tx *gorm.DB, lockOwner func(*gorm.DB, string) error) api.OwnerDeleter {
	return deletion{tx: database.NewHandle(tx), lock: lockOwner}
}

func (d deletion) DeleteOwner(_ context.Context, kind api.OwnerKind, id string) error {
	if err := deleteOwner(d.tx.For(context.Background()), d.lock, kind, id); err != nil {
		return apperr.Wrap(err, http.StatusInternalServerError, apperr.RequestFailed, http.StatusText(http.StatusInternalServerError), nil)
	}
	return nil
}
