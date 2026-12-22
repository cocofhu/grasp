package flow

import (
	"context"

	"github.com/cocofhu/grasp/internal/archguard/testdata/transactions/internal/artifacts"
	"github.com/cocofhu/grasp/internal/archguard/testdata/transactions/internal/rows"
	"github.com/cocofhu/grasp/plugins/storage/database"
	"gorm.io/gorm"
)

type Operations struct{}

var _ = func(db *gorm.DB) error {
	return db.Transaction(func(tx *gorm.DB) error {
		if err := tx.Delete(&rows.Order{}).Error; err != nil {
			return err
		}
		return artifacts.DeleteContext(database.WithTx(context.Background(), tx))
	})
}

func (Operations) Registered(db *gorm.DB) error {
	return db.Transaction(func(tx *gorm.DB) error {
		if err := tx.Delete(&rows.Order{}).Error; err != nil {
			return err
		}
		return artifacts.DeleteContext(database.WithTx(context.Background(), tx))
	})
}

func (Operations) Unregistered(db *gorm.DB) error {
	return db.Transaction(func(tx *gorm.DB) error {
		if err := tx.Delete(&rows.Order{}).Error; err != nil {
			return err
		}
		return artifacts.DeleteContext(database.WithTx(context.Background(), tx))
	})
}
