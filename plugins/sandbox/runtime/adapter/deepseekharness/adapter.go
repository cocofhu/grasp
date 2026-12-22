package deepseekharness

import (
	"github.com/cocofhu/grasp/internal/clicatalog"
	"github.com/cocofhu/grasp/plugins/sandbox/runtime/api"
)

func New[P any]() api.Adapter[P] {
	return api.ForACP[P](api.Name(clicatalog.BackendDeepSeekHarness))
}
