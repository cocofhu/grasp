package models

import "github.com/cocofhu/grasp/internal/modelrouting"

// ModelBindingKind describes how a model selection resolves its credential.
type ModelBindingKind = modelrouting.BindingKind

const (
	ModelBindingUnset         = modelrouting.BindingKindUnset
	ModelBindingPlatform      = modelrouting.BindingPlatform
	ModelBindingConnection    = modelrouting.BindingConnection
	ModelBindingConfiguration = modelrouting.BindingConfiguration
)

// ModelRoutingState is the activation state of a saved connection or configuration.
type ModelRoutingState = modelrouting.RoutingState

const (
	ModelRoutingStateUnset    = modelrouting.RoutingStateUnset
	ModelRoutingStateActive   = modelrouting.RoutingActive
	ModelRoutingStateDisabled = modelrouting.RoutingDisabled
)

// ModelCatalogSource identifies how a model entered a connection's catalog.
type ModelCatalogSource = modelrouting.CatalogSource

const (
	ModelCatalogSourceUnset      = modelrouting.CatalogSourceUnset
	ModelCatalogSourceManual     = modelrouting.CatalogSourceManual
	ModelCatalogSourceDiscovered = modelrouting.CatalogSourceDiscovered
)

// ModelInputKind is an input modality accepted by a catalog model.
//
//grasp:enum
type ModelInputKind string

const (
	ModelInputText  ModelInputKind = "text"
	ModelInputImage ModelInputKind = "image"
)

// ModelAuthScheme selects the request header used to authenticate to a connection.
type ModelAuthScheme = modelrouting.AuthScheme

const (
	ModelAuthUnset  = modelrouting.AuthSchemeUnset
	ModelAuthBearer = modelrouting.AuthBearer
	ModelAuthAPIKey = modelrouting.AuthAPIKey
)
