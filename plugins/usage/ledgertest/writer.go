package ledgertest

import (
	"gorm.io/gorm"

	"github.com/cocofhu/grasp/plugins/usage"
	"github.com/cocofhu/grasp/plugins/usage/api/usageinput"
)

// Writer constructs the same bound writer used by the server.
func Writer(db *gorm.DB) usageinput.Reporter {
	return usage.New(db)
}
