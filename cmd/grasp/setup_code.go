package main

import (
	"fmt"
	"github.com/cocofhu/grasp/internal/serverschema"

	"github.com/cocofhu/grasp/internal/config"
	"github.com/cocofhu/grasp/plugins/identity/accounts"
	"github.com/cocofhu/grasp/plugins/storage/database"
)

func printSetupCode(cfg *config.Config) error {
	db, err := database.NewSchema(serverschema.Tables(), serverschema.SeedInstallation, serverschema.TenantID).OpenExisting(cfg.Database)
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
