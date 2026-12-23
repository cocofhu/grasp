package main

import (
	"context"
	"os"

	"github.com/cocofhu/grasp/cmd/grasp/config"
	"github.com/cocofhu/grasp/cmd/grasp/serverschema"
	credential "github.com/cocofhu/grasp/plugins/agent/credentials"
	"github.com/cocofhu/grasp/plugins/identity/audit"
	"github.com/cocofhu/grasp/plugins/storage/database"
)

func rotateSecrets(ctx context.Context, cfg *config.Config) error {
	db, err := serverschema.New().OpenExisting(cfg.Database)
	if err != nil {
		return err
	}
	defer func() { _ = database.Close(db) }()
	return credential.New(db, nil).RotateSecretsKey(ctx, cfg.SecretsKey(), os.Getenv("GRASP_NEXT_SECRETS_KEY"), audit.New(db))
}
