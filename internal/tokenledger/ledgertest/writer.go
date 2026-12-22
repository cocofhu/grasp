package ledgertest

import (
	"gorm.io/gorm"

	"github.com/cocofhu/grasp/internal/tokenledger"
	"github.com/cocofhu/grasp/internal/tokenledger/api"
)

// Writer constructs the same bound writer used by the server.
func Writer(db *gorm.DB) api.Writer {
	return tokenledger.New(db).Writer()
}
