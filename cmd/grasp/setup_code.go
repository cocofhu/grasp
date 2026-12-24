package main

import (
	"fmt"

	"github.com/cocofhu/grasp/cmd/grasp/config"
	"github.com/cocofhu/grasp/cmd/grasp/serverschema"
	identity "github.com/cocofhu/grasp/plugins/identity/accounts"
	"github.com/cocofhu/grasp/plugins/storage/database"
)

func printSetupCode(cfg *config.Config) error {
	db, err := serverschema.New().OpenExisting(cfg.Database)
	if err != nil {
		return err
	}
	defer func() { _ = database.Close(db) }()
	code, err := identity.NewAuth(db, nil).Ports.Installation.IssueSetupCode(db.Statement.Context)
	if err != nil {
		return err
	}
	_, err = fmt.Println(code)
	return err
}
