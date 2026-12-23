package store

import (
	"time"

	"github.com/cocofhu/grasp/plugins/agent/catalog/api/clicatalog"
	"github.com/cocofhu/grasp/plugins/agent/modelconfig/api/modelrouting"
)

// ModelConnection stores a service connection and credential reference.
type ModelConnection struct {
	ID           string `gorm:"primaryKey"`
	Name         string
	ProviderID   string
	Protocol     string
	BaseURL      string
	CredentialID string               `gorm:"index"`
	Auth         modelrouting.Auth    `gorm:"serializer:json"`
	Service      modelrouting.Service `gorm:"serializer:json"`
	Models       []modelrouting.Model `gorm:"serializer:json"`
	State        modelrouting.RoutingState
	Revision     uint64
	CreatedAt    time.Time
	UpdatedAt    time.Time
	// Read-only capabilities derived from the endpoint and saved model IDs.
	ModelServiceTiers map[string][]string `gorm:"-"`
}

// ModelConfiguration persists a coding tool and concrete model binding.
type ModelConfiguration struct {
	ID        string `gorm:"primaryKey"`
	Name      string
	Backend   clicatalog.Backend
	Binding   modelrouting.Binding `gorm:"serializer:json"`
	State     modelrouting.RoutingState
	Revision  uint64
	CreatedAt time.Time
	UpdatedAt time.Time
}
