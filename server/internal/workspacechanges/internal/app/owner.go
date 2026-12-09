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
	db   database.Handle
	lock func(context.Context, string) error
}

// NewOwnerDeletion joins the owner cleanup to the transaction in the context.
func NewOwnerDeletion(db *gorm.DB, lockOwner func(context.Context, string) error) api.OwnerDeleter {
	return deletion{db: database.NewHandle(db), lock: lockOwner}
}

func (d deletion) DeleteOwner(ctx context.Context, kind api.OwnerKind, id string) error {
	return wrapOwnerDeletion(deleteOwner(d.db.For(ctx), func() error { return d.lock(ctx, id) }, kind, id))
}

func wrapOwnerDeletion(err error) error {
	if err != nil {
		return apperr.Wrap(err, http.StatusInternalServerError, apperr.RequestFailed, http.StatusText(http.StatusInternalServerError), nil)
	}
	return nil
}

type transactionDeletion struct {
	db        database.Handle
	lockOwner func(*gorm.DB, string) error
}

func (d transactionDeletion) DeleteOwner(_ context.Context, kind api.OwnerKind, id string) error {
	tx := d.db.Connection()
	return wrapOwnerDeletion(deleteOwner(tx, func() error { return d.lockOwner(tx, id) }, kind, id))
}

func Deletion(tx *gorm.DB, lockOwner func(*gorm.DB, string) error) api.OwnerDeleter {
	return transactionDeletion{db: database.NewHandle(tx), lockOwner: lockOwner}
}
