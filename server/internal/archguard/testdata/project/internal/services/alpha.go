package services

import (
	"gorm.io/gorm"

	"github.com/cocofhu/grasp/internal/archguard/testdata/project/internal/base"
)

func Alpha(db *gorm.DB) {
	Flow()
	Worker{}.Run()
	var _ []*base.ForeignRow
	db.Table("foreign_logs")
	db.Table("unregistered_tables")
	base.Helper()
	local()
}

func local() {}
