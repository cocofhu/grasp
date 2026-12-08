package services

import (
	"context"

	"github.com/cocofhu/grasp/internal/credential"
	"github.com/cocofhu/grasp/internal/lifecycle"
	modelconfigapi "github.com/cocofhu/grasp/internal/modelconfig/api"
	"gorm.io/gorm"
)

func NewCredentialService(db *gorm.DB, deleteModelConnections modelconfigapi.DeleteCredentialConnections) *CredentialService {
	var remove func(context.Context, string) error
	if deleteModelConnections != nil {
		remove = lifecycle.NewCredentialRemoval(db, credential.NewRemoval(db), deleteModelConnections).RemoveCredential
	}
	return &CredentialService{Service: credential.New(db, remove), db: db}
}
