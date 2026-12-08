package app

import (
	"context"
	"errors"

	"github.com/cocofhu/grasp/internal/credential/internal/store"
	"github.com/cocofhu/grasp/internal/models"
	"gorm.io/gorm"
)

type Removal struct{ rows *store.Store }

func NewRemoval(db *gorm.DB) *Removal { return &Removal{rows: store.New(db, nil)} }

func (r *Removal) RequiresConnectionCleanup(ctx context.Context, credentialID string) (bool, error) {
	row, err := r.rows.GetFor(ctx, credentialID)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return false, ErrCredentialNotFound
	}
	if err != nil {
		return false, err
	}
	return requiresConnectionCleanup(row)
}

func requiresConnectionCleanup(row store.Credential) (bool, error) {
	if !currentCredential(row) {
		return false, ErrCredentialNotFound
	}
	purpose, _, _, _ := credentialDomain(row)
	return purpose == string(models.CredentialPurposeModelAPI), nil
}

func (r *Removal) Delete(ctx context.Context, credentialID string) error {
	return r.rows.Delete(ctx, credentialID)
}
