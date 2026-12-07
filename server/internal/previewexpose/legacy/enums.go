package previewexpose

// HTTPScheme names the URL schemes allowed for HTTP endpoints.
//
//grasp:enum
type HTTPScheme string

const (
	SchemeHTTP  HTTPScheme = "http"
	SchemeHTTPS HTTPScheme = "https"
)

// Valid reports whether the scheme is HTTP or HTTPS.
func (s HTTPScheme) Valid() bool {
	return s == SchemeHTTP || s == SchemeHTTPS
}

// GatewayTransport identifies how a gateway connection exposes its endpoints.
//
//grasp:enum
type GatewayTransport string

const (
	TransportUnset   GatewayTransport = ""
	TransportDirect  GatewayTransport = "direct"
	TransportGateway GatewayTransport = "gateway"
)
