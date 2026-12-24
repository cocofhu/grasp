package storage

import (
	"github.com/cocofhu/grasp/plugins/conversation/records/api"
	"github.com/cocofhu/grasp/plugins/conversation/records/internal/store"
)

func BindingFor(row *api.Session) api.ChatBinding { return store.BindingFor(row) }
