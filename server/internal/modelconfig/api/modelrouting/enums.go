package modelrouting

// BindingKind identifies how a model binding obtains its configuration.
//
//grasp:enum
type BindingKind string

const (
	BindingKindUnset     BindingKind = ""
	BindingPlatform      BindingKind = "platform"
	BindingConnection    BindingKind = "connection"
	BindingConfiguration BindingKind = "configuration"
)

// RoutingState is the activation state of a saved connection or configuration.
//
//grasp:enum
type RoutingState string

const (
	RoutingStateUnset RoutingState = ""
	RoutingActive     RoutingState = "active"
	RoutingDisabled   RoutingState = "disabled"
)

// AuthScheme selects the request header used to authenticate to a connection.
//
//grasp:enum
type AuthScheme string

const (
	AuthSchemeUnset AuthScheme = ""
	AuthBearer      AuthScheme = "bearer"
	AuthAPIKey      AuthScheme = "x-api-key"
)

// CatalogSource identifies how a model entered a connection's catalog.
//
//grasp:enum
type CatalogSource string

const (
	CatalogSourceUnset      CatalogSource = ""
	CatalogSourceManual     CatalogSource = "manual"
	CatalogSourceDiscovered CatalogSource = "discovered"
)

// InputKind is an input modality accepted by a catalog model.
//
//grasp:enum
type InputKind string

const (
	InputText  InputKind = "text"
	InputImage InputKind = "image"
)
