package handlers

import modelconfighttp "github.com/cocofhu/grasp/internal/modelconfig/httpapi"

// ModelConfigRouteConfig connects the workspace model routes to their services.
func (h *Handlers) ModelConfigRouteConfig() modelconfighttp.Config {
	return modelconfighttp.Config{
		Connections: h.ModelConnections, Configurations: h.ModelConfigurations,
		WriteError: writeError, WriteErrorStatus: writeErrorStatus, WriteCodedError: writeCodedError,
	}
}
