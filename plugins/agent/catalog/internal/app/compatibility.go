package app

import (
	"slices"

	"github.com/cocofhu/grasp/plugins/agent/api/grants"
	"github.com/cocofhu/grasp/plugins/agent/catalog/api/clicatalog"
)

// Apply to fresh reads only. The snapshot, ZIP exports and the shared cache
// retain the original grants so each server projects its own supported tools.
var profileCompatibility = clicatalog.CompatibilityChain[*Agent]{
	{Apply: filterUnsupportedTools},
}

func filterUnsupportedTools(a *Agent) error {
	if a.Capabilities != nil {
		a.Capabilities.Tools = slices.DeleteFunc(a.Capabilities.Tools, func(tool string) bool {
			return !grants.IsGrantable(tool)
		})
	}
	return nil
}
