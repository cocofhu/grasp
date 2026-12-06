package models

// ModelBindingKind describes how a model selection resolves its credential.
//
//grasp:enum
type ModelBindingKind string

const (
	ModelBindingUnset         ModelBindingKind = ""
	ModelBindingPlatform      ModelBindingKind = "platform"
	ModelBindingConnection    ModelBindingKind = "connection"
	ModelBindingConfiguration ModelBindingKind = "configuration"
)

// ModelRoutingState is the activation state of a saved connection or configuration.
//
//grasp:enum
type ModelRoutingState string

const (
	ModelRoutingStateUnset    ModelRoutingState = ""
	ModelRoutingStateActive   ModelRoutingState = "active"
	ModelRoutingStateDisabled ModelRoutingState = "disabled"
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
	ModelAuthBearer ModelAuthScheme = "bearer"
	ModelAuthAPIKey ModelAuthScheme = "x-api-key"
)
