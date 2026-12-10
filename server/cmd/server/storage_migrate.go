package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"syscall"

	"github.com/cocofhu/grasp/internal/config"
	"github.com/cocofhu/grasp/internal/filestore/migrate"
)

func runStorageMigration(cfgPath string, args []string) error {
	flags := flag.NewFlagSet("storage-migrate", flag.ContinueOnError)
	toLocal := flags.Bool("to-local", false, "copy S3 objects back to the local store")
	initializeEmpty := flags.Bool("initialize-empty", false, "initialize an empty prefix for a new installation")
	if err := flags.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil
		}
		return err
	}
	if flags.NArg() > 1 || (*toLocal && *initializeEmpty) {
		return errors.New("usage: server storage-migrate [--to-local | --initialize-empty] [config.yaml]")
	}
	if flags.NArg() == 1 {
		cfgPath = flags.Arg(0)
	}
	if err := config.Load(cfgPath); err != nil {
		return err
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	result, err := migrate.Copy(ctx, config.GetConfig().Storage, *toLocal, *initializeEmpty)
	if err != nil {
		return err
	}
	_, err = fmt.Fprintf(os.Stdout, "Verified storage objects: %d already present, %d copied\n", result.Verified, result.Copied)
	return err
}
