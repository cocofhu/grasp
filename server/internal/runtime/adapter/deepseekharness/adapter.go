package deepseekharness

import (
	"github.com/cocofhu/grasp/internal/models"
	"github.com/cocofhu/grasp/internal/runtime/api"
)

func New[P any]() api.Adapter[P] {
	return api.ForACP[P](api.Name(models.AcpBackendDeepSeekHarness))
}
