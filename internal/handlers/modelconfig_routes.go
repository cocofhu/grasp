package handlers

import modelconfighttp "github.com/cocofhu/grasp/plugins/agent/modelconfig/httpapi"

// ModelConfigRouteConfig connects the installation model routes to their services.
func (h *Handlers) ModelConfigRouteConfig() modelconfighttp.Config {
	return modelconfighttp.Config{
		Connections: h.ModelConnections, Configurations: h.ModelConfigurations,
		WriteError: writeError, WriteErrorStatus: writeErrorStatus,
	}
}
