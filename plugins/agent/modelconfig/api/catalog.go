package api

import (
	"slices"

	"github.com/cocofhu/grasp/plugins/agent/catalog/api/clicatalog"
	"github.com/cocofhu/grasp/plugins/agent/modelconfig/api/modelrouting"
	"github.com/cocofhu/grasp/plugins/agent/modelconfig/api/toolpolicy"
)

// CatalogConnections keeps the model subset exposed by the offered configurations.
type CatalogConnections struct {
	connections map[string]modelrouting.Connection
	models      map[string]map[string]bool
}

func (c *CatalogConnections) Include(connection modelrouting.Connection, binding modelrouting.Binding) {
	if c.connections == nil {
		c.connections = make(map[string]modelrouting.Connection)
		c.models = make(map[string]map[string]bool)
	}
	if c.models[connection.ID] == nil {
		c.models[connection.ID] = make(map[string]bool)
		c.connections[connection.ID] = modelrouting.Connection{
			ID: connection.ID, Name: connection.Name, ProviderID: connection.ProviderID, Models: connection.Models, State: connection.State,
		}
	}
	for _, id := range append([]string{binding.ModelID}, binding.AuxiliaryModelIDs...) {
		c.models[connection.ID][id] = true
	}
}

func (c *CatalogConnections) List() []modelrouting.Connection {
	connections := make([]modelrouting.Connection, 0, len(c.connections))
	for id, connection := range c.connections {
		connection.Models = slices.DeleteFunc(slices.Clone(connection.Models), func(model modelrouting.Model) bool {
			return !c.models[id][model.ID]
		})
		connections = append(connections, connection)
	}
	return connections
}

func CatalogEfforts(config modelrouting.Configuration, connection *modelrouting.Connection) map[string][]string {
	binding := config.Binding
	efforts := make(map[string][]string)
	for _, id := range append([]string{binding.ModelID}, binding.AuxiliaryModelIDs...) {
		options := toolpolicy.ReasoningEfforts(string(config.Backend), id, connection)
		if config.Backend == clicatalog.BackendOpenCode {
			options = toolpolicy.SessionEffortChoices(options, binding.ToolSettings.ModelEfforts[id])
		}
		efforts[id] = options
	}
	return efforts
}
