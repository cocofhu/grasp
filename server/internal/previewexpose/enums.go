package previewexpose

import "github.com/cocofhu/grasp/internal/previewexpose/origin"

type HTTPScheme = origin.HTTPScheme

const (
	SchemeHTTP  = origin.SchemeHTTP
	SchemeHTTPS = origin.SchemeHTTPS
)

// GatewayTransport identifies how a gateway connection exposes its endpoints.
//
//grasp:enum
type GatewayTransport string

const (
	TransportUnset   GatewayTransport = ""
	TransportDirect  GatewayTransport = "direct"
	TransportGateway GatewayTransport = "gateway"
	TransportRunner  GatewayTransport = "runner"
)
