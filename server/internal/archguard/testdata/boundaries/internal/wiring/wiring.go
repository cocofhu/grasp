package wiring

import (
	"github.com/cocofhu/grasp/internal/archguard/testdata/boundaries/internal/caller"
	"github.com/cocofhu/grasp/internal/archguard/testdata/boundaries/internal/database"
	"github.com/cocofhu/grasp/internal/archguard/testdata/boundaries/internal/store"
)

func Wire() int { return caller.Call(database.Handle{}) + store.Open() }
