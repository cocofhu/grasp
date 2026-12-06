package models

import "github.com/cocofhu/grasp/internal/modelrouting"

// ModelBindingKind describes how a model selection resolves its credential.
//
//grasp:enum
type ModelBindingKind string

const (
	ModelBindingUnset         ModelBindingKind = ""
	ModelBindingPlatform      ModelBindingKind = modelrouting.BindingPlatform
	ModelBindingConnection    ModelBindingKind = modelrouting.BindingConnection
	ModelBindingConfiguration ModelBindingKind = modelrouting.BindingConfiguration
)

// ModelRoutingState is the activation state of a saved connection or configuration.
//
//grasp:enum
type ModelRoutingState string

const (
	ModelRoutingStateUnset    ModelRoutingState = ""
	ModelRoutingStateActive   ModelRoutingState = modelrouting.RoutingActive
	ModelRoutingStateDisabled ModelRoutingState = modelrouting.RoutingDisabled
)

// ModelCatalogSource identifies how a model entered a connection's catalog.
//
//grasp:enum
type ModelCatalogSource string

const (
	ModelCatalogSourceUnset      ModelCatalogSource = ""
	ModelCatalogSourceManual     ModelCatalogSource = "manual"
	ModelCatalogSourceDiscovered ModelCatalogSource = "discovered"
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
//
//grasp:enum
type ModelAuthScheme string

const (
	ModelAuthUnset  ModelAuthScheme = ""
	ModelAuthBearer ModelAuthScheme = modelrouting.AuthBearer
	ModelAuthAPIKey ModelAuthScheme = modelrouting.AuthAPIKey
)
