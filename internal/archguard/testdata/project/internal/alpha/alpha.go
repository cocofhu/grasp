package alpha

import (
	"gorm.io/gorm"

	"github.com/cocofhu/grasp/internal/archguard/testdata/project/internal/base"
	"github.com/cocofhu/grasp/internal/archguard/testdata/project/internal/beta/api"
	"github.com/cocofhu/grasp/internal/archguard/testdata/project/internal/flow"
)

func Alpha(db *gorm.DB) {
	flow.Flow()
	api.Worker{}.Run()
	var _ []*base.ForeignRow
	db.Table("foreign_logs")
	db.Table("unregistered_tables")
	base.Helper()
	local()
}

func local() {}
