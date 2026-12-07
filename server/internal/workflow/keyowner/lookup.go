// Package keyowner provides the workflow existence check for key creation.
package keyowner

import (
	"context"
	"errors"

	"github.com/cocofhu/grasp/internal/models"
	"gorm.io/gorm"
)

var ErrNotFound = errors.New("workflow not found")

type Lookup struct {
	db *gorm.DB
}

func New(db *gorm.DB) Lookup {
	return Lookup{db: db}
}

// Check executes the original lookup using the context already bound to the DB.
func (l Lookup) Check(_ context.Context, id string) error {
	var workflow models.WorkflowDef
	if err := l.db.First(&workflow, "id = ?", id).Error; err != nil {
		return ErrNotFound
	}
	return nil
}
