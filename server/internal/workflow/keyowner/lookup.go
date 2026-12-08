// Package keyowner provides the workflow existence check for key creation.
package keyowner

import (
	"context"

	"github.com/cocofhu/grasp/internal/workflow/api"
	"github.com/cocofhu/grasp/internal/workflow/internal/store"
	"gorm.io/gorm"
)

var ErrNotFound = api.ErrWorkflowNotFound

type Lookup struct{ store *store.Store }

func New(db *gorm.DB) Lookup {
	return Lookup{store: store.New(db)}
}

// Check executes the original lookup using the context already bound to the DB.
func (l Lookup) Check(_ context.Context, id string) error {
	if _, err := l.store.Head(id); err != nil {
		return ErrNotFound
	}
	return nil
}
