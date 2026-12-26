package ledgertest

import (
	"gorm.io/gorm"

	tokenledger "github.com/cocofhu/grasp/plugins/identity/usage"
	"github.com/cocofhu/grasp/plugins/identity/usage/api/usageinput"
)

// Writer constructs the same bound writer used by the server.
func Writer(db *gorm.DB) usageinput.Reporter {
	return tokenledger.New(db)
}
