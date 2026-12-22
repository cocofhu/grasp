package store

import (
	"github.com/cocofhu/grasp/plugins/storage/database"
	gormAlias "gorm.io/gorm"
)

type DBPointer = *gormAlias.DB

type Legacy struct {
	Direct *gormAlias.DB
	Alias  DBPointer
	*gormAlias.DB
}

type Current struct {
	DB       database.Handle
	Callback func(*gormAlias.DB)
}

func New(db *gormAlias.DB) Current {
	return Current{DB: database.NewHandle(db)}
}
