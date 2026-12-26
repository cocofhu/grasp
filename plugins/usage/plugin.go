// Package usage owns token accounting and recovery for an installation.
package usage

import (
	"context"

	"gorm.io/gorm"

	"github.com/cocofhu/grasp/kernel/registry"
	"github.com/cocofhu/grasp/plugins/storage/objectstore"
	"github.com/cocofhu/grasp/plugins/usage/api/queries"
	"github.com/cocofhu/grasp/plugins/usage/api/usageinput"
)

type Inputs struct {
	DB     *gorm.DB
	Bucket objectstore.Bucket `cap:"storage.usage"`
}

type Outputs struct {
	Reporter usageinput.Reporter
	Ledger   *queries.Reader `cap:"usage.ledger"`
}

func Register(env registry.Env, in Inputs) (Outputs, error) {
	ledger := New(in.DB)
	if err := ledger.Start(in.Bucket); err != nil {
		return Outputs{}, err
	}
	env.OnStop(func(context.Context) error {
		ledger.Stop()
		return nil
	})
	return Outputs{Reporter: ledger, Ledger: queries.ReaderFor(in.DB)}, nil
}
