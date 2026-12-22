package orders

import (
	"context"

	"github.com/cocofhu/grasp/internal/archguard/testdata/transactions/internal/artifacts"
	"github.com/cocofhu/grasp/internal/archguard/testdata/transactions/internal/rows"
	"github.com/cocofhu/grasp/plugins/storage/database"
	gormAlias "gorm.io/gorm"
)

type databaseConnection = gormAlias.DB

type fakeDB struct{}

func (fakeDB) Transaction(func(*gormAlias.DB) error) error { return nil }
func (fakeDB) Table(string)                                {}
func (fakeDB) Model(any)                                   {}

func WithTx(ctx context.Context, _ *gormAlias.DB) context.Context { return ctx }

func GORMArguments(db *databaseConnection, order *rows.Order, files []rows.Artifact) error {
	return db.Transaction(func(tx *databaseConnection) error {
		if err := tx.Create(order).Error; err != nil {
			return err
		}
		return tx.Create(&files).Error
	})
}

func LiteralDeletes(db *gormAlias.DB) error {
	return db.Transaction(func(tx *gormAlias.DB) error {
		for _, row := range []any{&rows.Order{}, &rows.Artifact{}} {
			if err := tx.Delete(row).Error; err != nil {
				return err
			}
		}
		return nil
	})
}

func SQLTableNames(db *gormAlias.DB) error {
	const files = "artifact" + "s"
	return (*gormAlias.DB).Transaction(db, func(tx *gormAlias.DB) error {
		if err := tx.Table("orders").Count(new(int64)).Error; err != nil {
			return err
		}
		return (*gormAlias.DB).Table(tx, files).Count(new(int64)).Error
	})
}

func DirectDB(db *gormAlias.DB) error {
	return db.Transaction(func(tx *gormAlias.DB) error {
		if err := tx.Delete(&rows.Order{}).Error; err != nil {
			return err
		}
		alias := tx.WithContext(context.Background())
		return artifacts.DeleteDB(alias)
	})
}

func DirectContext(db *gormAlias.DB, removal artifacts.Remover, branch bool) error {
	return db.Transaction(func(tx *gormAlias.DB) error {
		if err := tx.Delete(&rows.Order{}).Error; err != nil {
			return err
		}
		var scoped = context.Background()
		if branch {
			scoped = database.WithTx(scoped, tx)
		}
		alias := scoped
		return removal.Remove(alias)
	})
}

func InterfaceDB(db *gormAlias.DB, removal artifacts.DBRemover) error {
	return db.Transaction(func(tx *gormAlias.DB) error {
		if err := tx.Delete(&rows.Order{}).Error; err != nil {
			return err
		}
		return removal.RemoveDB(tx)
	})
}

type localRemover interface {
	RemoveDB(*gormAlias.DB) error
	Remove(context.Context) error
}

func LocalInterface(db *gormAlias.DB, removal localRemover) error {
	return db.Transaction(func(tx *gormAlias.DB) error {
		if err := tx.Delete(&rows.Order{}).Error; err != nil {
			return err
		}
		if err := removal.RemoveDB(tx); err != nil {
			return err
		}
		return removal.Remove(database.WithTx(context.Background(), tx))
	})
}

func HandleFor(db *gormAlias.DB, owner database.Handle) error {
	return db.Transaction(func(tx *gormAlias.DB) error {
		if err := tx.Delete(&rows.Order{}).Error; err != nil {
			return err
		}
		return artifacts.DeleteDB(owner.For(database.WithTx(context.Background(), tx)))
	})
}

func Savepoint(db *gormAlias.DB) error {
	return db.Transaction(func(tx *gormAlias.DB) error {
		if err := tx.Delete(&rows.Order{}).Error; err != nil {
			return err
		}
		return tx.Transaction(func(nested *gormAlias.DB) error {
			return artifacts.DeleteContext(database.WithTx(context.Background(), nested))
		})
	})
}

func RegisteredDomain(db *gormAlias.DB) error {
	return db.Transaction(func(tx *gormAlias.DB) error {
		if err := tx.Delete(&rows.Order{}).Error; err != nil {
			return err
		}
		return tx.Delete(&rows.Artifact{}).Error
	})
}

func SameTable(db *gormAlias.DB, outside rows.Artifact) error {
	return db.Transaction(func(tx *gormAlias.DB) error {
		return tx.Create(&rows.Order{ID: outside.ID}).Error
	})
}

func OrdinaryContext(db *gormAlias.DB) error {
	return db.Transaction(func(tx *gormAlias.DB) error {
		if err := tx.Delete(&rows.Order{}).Error; err != nil {
			return err
		}
		ctx := database.WithTx(context.Background(), tx)
		ctx = context.WithValue(context.Background(), struct{}{}, ctx)
		return artifacts.DeleteContext(ctx)
	})
}

func UnrelatedContext(db *gormAlias.DB) error {
	return db.Transaction(func(tx *gormAlias.DB) error {
		if err := tx.Delete(&rows.Order{}).Error; err != nil {
			return err
		}
		return artifacts.DeleteContext(database.WithTx(context.Background(), db))
	})
}

func UnmodifiedContext(db *gormAlias.DB) error {
	return db.Transaction(func(tx *gormAlias.DB) error {
		if err := tx.Delete(&rows.Order{}).Error; err != nil {
			return err
		}
		ctx := context.Background()
		_ = database.WithTx(ctx, tx)
		return artifacts.DeleteContext(ctx)
	})
}

func SameSpelling(db *gormAlias.DB, outside *rows.Artifact) error {
	return db.Transaction(func(tx *gormAlias.DB) error {
		fakeDB{}.Table("artifacts")
		fakeDB{}.Model(outside)
		if err := artifacts.DeleteContext(WithTx(context.Background(), tx)); err != nil {
			return err
		}
		return tx.Delete(&rows.Order{}).Error
	})
}

func FakeTransaction() error {
	return fakeDB{}.Transaction(func(tx *gormAlias.DB) error {
		return tx.Delete(&rows.Order{}).Delete(&rows.Artifact{}).Error
	})
}

func RawAndHelper(db *gormAlias.DB) error {
	return db.Transaction(func(tx *gormAlias.DB) error {
		if err := tx.Delete(&rows.Order{}).Error; err != nil {
			return err
		}
		if err := tx.Exec("DELETE FROM artifacts").Error; err != nil {
			return err
		}
		return localHelper(tx)
	})
}

func localHelper(tx *gormAlias.DB) error { return tx.Delete(&rows.Artifact{}).Error }
