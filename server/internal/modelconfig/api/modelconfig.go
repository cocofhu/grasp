// Package api defines transport-neutral model configuration ports.
package api

import (
	"context"
	"errors"

	"github.com/cocofhu/grasp/internal/modelrouting"
)

var (
	ErrModelConnectionNotFound    = errors.New("model connection not found")
	ErrModelConnectionInvalid     = errors.New("invalid model connection")
	ErrModelBindingInvalid        = errors.New("invalid model binding")
	ErrModelConfigurationNotFound = errors.New("model configuration not found")
	ErrModelConfigurationInvalid  = errors.New("invalid model configuration")
	ErrModelDiscovery             = errors.New("model discovery unavailable")
)

type BindingResolver interface {
	Resolve(backend string, binding modelrouting.Binding) (modelrouting.Resolved, error)
}

// DeleteCredentialConnections removes only model connection rows within the
// caller's credential removal work unit.
type DeleteCredentialConnections func(ctx context.Context, credentialID string) error

// Connection is the metadata for a saved model provider connection.
type Connection = modelrouting.Connection

// Configuration is a saved tool and model combination.
type Configuration = modelrouting.Configuration

// Model is one entry in a connection's model catalog.
type Model = modelrouting.Model

// ToolCapabilities lists the model routing capabilities of the available tools.
func ToolCapabilities() []modelrouting.Capability { return modelrouting.Capabilities() }

type Connections interface {
	BindingResolver
	List() ([]Connection, error)
	Get(id string) (Connection, error)
	Create(connection Connection) (Connection, error)
	Update(id string, connection Connection) (Connection, error)
	Delete(id string) error
	DiscoverModels(ctx context.Context, id string) ([]Model, error)
}

type ConfigurationReader interface {
	Get(id string) (Configuration, error)
}

type Configurations interface {
	ConfigurationReader
	List() ([]Configuration, error)
	Create(configuration Configuration) (Configuration, error)
	Update(id string, configuration Configuration) (Configuration, error)
	Delete(id string) error
}
