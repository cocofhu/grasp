package lifecycletest

import (
	"context"

	"gorm.io/gorm"

	credential "github.com/cocofhu/grasp/plugins/agent/credentials"
	"github.com/cocofhu/grasp/plugins/agent/lifecycle"
	modelconfigapi "github.com/cocofhu/grasp/plugins/agent/modelconfig/api"
)

// NewCredentialService connects the Credential module to its real removal transaction.
func NewCredentialService(db *gorm.DB, deleteConnections modelconfigapi.DeleteCredentialConnections) *credential.Service {
	var remove func(context.Context, string) error
	if deleteConnections != nil {
		remove = lifecycle.NewCredentialRemoval(db, credential.NewRemoval(db), deleteConnections).RemoveCredential
	}
	return credential.New(db, remove)
}
