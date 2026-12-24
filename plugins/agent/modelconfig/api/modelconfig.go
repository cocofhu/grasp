// Package api defines transport-neutral model configuration ports.
package api

import (
	"context"
	"errors"

	"github.com/cocofhu/grasp/plugins/agent/modelconfig/api/modelrouting"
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

// ConnectionWrite runs the model store mutation under the installation account lock.
type ConnectionWrite func(context.Context, string, func(context.Context) error) error

type Connections interface {
	BindingResolver
	ResolveConfiguration(backend string, ref modelrouting.AgentBinding) (modelrouting.Resolved, error)
	List() ([]modelrouting.Connection, error)
	Get(id string) (modelrouting.Connection, error)
	Create(connection modelrouting.Connection) (modelrouting.Connection, error)
	Update(id string, connection modelrouting.Connection) (modelrouting.Connection, error)
	Delete(id string) error
	DiscoverModels(ctx context.Context, id string) ([]modelrouting.Model, error)
}

type ConfigurationReader interface {
	Get(id string) (modelrouting.Configuration, error)
}

type Configurations interface {
	ConfigurationReader
	List() ([]modelrouting.Configuration, error)
	Create(configuration modelrouting.Configuration) (modelrouting.Configuration, error)
	Update(id string, configuration modelrouting.Configuration) (modelrouting.Configuration, error)
	Delete(id string) error
}
