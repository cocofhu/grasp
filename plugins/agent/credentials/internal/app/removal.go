package app

import (
	"context"
	"errors"

	"gorm.io/gorm"

	"github.com/cocofhu/grasp/plugins/agent/credentials/internal/store"
	"github.com/cocofhu/grasp/internal/models"
)

type Removal struct{ rows *store.Store }

func NewRemoval(db *gorm.DB) *Removal { return &Removal{rows: store.New(db)} }

func (r *Removal) RequiresConnectionCleanup(ctx context.Context, credentialID string) (bool, error) {
	row, err := r.rows.Get(ctx, credentialID)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return false, ErrCredentialNotFound
	}
	if err != nil {
		return false, err
	}
	if !currentCredential(row) {
		return false, ErrCredentialNotFound
	}
	purpose, _, _, _ := credentialDomain(row)
	return purpose == string(models.CredentialPurposeModelAPI), nil
}

func (r *Removal) Delete(ctx context.Context, credentialID string) error {
	return r.rows.Delete(ctx, credentialID)
}

func (r *Removal) removeLocal(ctx context.Context, credentialID string) error {
	return r.rows.Transaction(ctx, func(txCtx context.Context) error {
		removeConnections, err := r.RequiresConnectionCleanup(txCtx, credentialID)
		if err != nil {
			return err
		}
		if removeConnections {
			return errors.New("model connection deletion is not configured")
		}
		return r.Delete(txCtx, credentialID)
	})
}
