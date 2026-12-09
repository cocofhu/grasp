package caller

import (
	"github.com/cocofhu/grasp/internal/archguard/testdata/boundaries/internal/database"
	"github.com/cocofhu/grasp/internal/archguard/testdata/boundaries/internal/store"
	"github.com/cocofhu/grasp/internal/archguard/testdata/boundaries/internal/store/api"
)

func Call(db database.Handle) int {
	_ = api.Get()
	return store.Open() + db.For() + db.Connection()
}
