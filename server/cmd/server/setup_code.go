package main

import (
	"fmt"

	"github.com/cocofhu/grasp/internal/config"
	"github.com/cocofhu/grasp/internal/database"
	"github.com/cocofhu/grasp/internal/identity/compat/auth"
)

func printSetupCode(cfg *config.Config) error {
	db, err := database.OpenExisting(cfg.Database)
	if err != nil {
		return err
	}
	defer func() { _ = database.Close(db) }()
	code, err := auth.NewService(db, nil).IssueSetupCode()
	if err != nil {
		return err
	}
	_, err = fmt.Println(code)
	return err
}
