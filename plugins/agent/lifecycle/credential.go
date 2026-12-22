// Package lifecycle coordinates cross-module deletion and cleanup.
package lifecycle

import (
	"context"

	"gorm.io/gorm"

	credentialapi "github.com/cocofhu/grasp/plugins/agent/credentials/api"
	modelconfigapi "github.com/cocofhu/grasp/plugins/agent/modelconfig/api"
	"github.com/cocofhu/grasp/plugins/storage/database"
)

type CredentialRemoval struct {
	db                database.Handle
	credentials       credentialapi.Removal
	deleteConnections modelconfigapi.DeleteCredentialConnections
}

func NewCredentialRemoval(db *gorm.DB, credentials credentialapi.Removal, deleteConnections modelconfigapi.DeleteCredentialConnections) *CredentialRemoval {
	return &CredentialRemoval{
		db: database.NewHandle(db), credentials: credentials, deleteConnections: deleteConnections,
	}
}

// RemoveCredential removes the account and its model connections in the
// original order inside one transaction.
func (r *CredentialRemoval) RemoveCredential(ctx context.Context, credentialID string) error {
	return r.db.For(ctx).Transaction(func(tx *gorm.DB) error {
		txCtx := database.WithTx(ctx, tx)
		removeConnections, err := r.credentials.RequiresConnectionCleanup(txCtx, credentialID)
		if err != nil {
			return err
		}
		if removeConnections {
			if err := r.deleteConnections(txCtx, credentialID); err != nil {
				return err
			}
		}
		return r.credentials.Delete(txCtx, credentialID)
	})
}
