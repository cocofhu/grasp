package main

import (
	"errors"
	"fmt"
	"os"

	"github.com/cocofhu/grasp/cmd/grasp/config"
	"github.com/cocofhu/grasp/cmd/grasp/serverschema"
	accounts "github.com/cocofhu/grasp/plugins/identity/accounts"
	"github.com/cocofhu/grasp/plugins/storage/database"
)

func printSetupCode(cfg *config.Config) (err error) {
	db, err := serverschema.New().OpenExisting(cfg.Database)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, database.Close(db)) }()
	ctx := db.Statement.Context
	client, err := accounts.OpenRedis(ctx, os.Getenv("GRASP_REDIS_URL"))
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, client.Close()) }()
	auth := accounts.NewAuth(db, nil, accounts.WithRedis(client))
	code, err := auth.Ports.Setup.IssueSetupCode(ctx)
	if err != nil {
		return err
	}
	_, err = fmt.Println(code)
	return err
}
