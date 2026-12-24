package app

import (
	"context"
	"errors"

	"gorm.io/gorm"

	"github.com/cocofhu/grasp/plugins/agent/credentials/api/envauth"
	"github.com/cocofhu/grasp/plugins/agent/credentials/internal/store"
)

type Removal struct{ rows *store.Store }

func NewRemoval(db *gorm.DB) *Removal { return &Removal{rows: store.New(db)} }

func (r *Removal) RequiresConnectionCleanup(ctx context.Context, credentialID string) (bool, error) {
	return lockAccount(ctx, r.rows, credentialID)
}

// LockConnectionAccount verifies a model account under the same lock as removal.
func LockConnectionAccount(ctx context.Context, db *gorm.DB, id string) error {
	valid, err := lockAccount(ctx, store.New(db), id)
	if err != nil {
		return err
	}
	if !valid {
		return ErrCredentialNotFound
	}
	return nil
}

func lockAccount(ctx context.Context, rows *store.Store, credentialID string) (bool, error) {
	row, err := rows.Lock(ctx, credentialID)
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
	return purpose == string(envauth.CredentialPurposeModelAPI), nil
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
