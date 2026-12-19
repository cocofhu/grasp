package sandboxgw

import (
	"encoding/base64"
	"strings"
)

// NewGatewayClient uses the same named connection as the local deployment.
func NewGatewayClient(baseURL, apiKey string) *GatewayClient {
	g := newConnection(baseURL, apiKey)
	g.id = "local"
	g.gateways = map[string]*GatewayClient{g.id: g}
	return g
}

func localID(native string) string { return qualifiedGatewayID("local", native) }
func testNativeID(id string) string {
	native, err := base64.RawURLEncoding.DecodeString(strings.TrimPrefix(id, "gw_local_"))
	if err != nil {
		panic(err)
	}
	return string(native)
}
