package gateway

import (
	"context"
	"encoding/base64"
	"net"
	"net/http"
	"strconv"
	"strings"

	"github.com/cocofhu/grasp/link"
)

type fixtureServices struct{}

func (*fixtureServices) OpenStream(context.Context, string, string, link.Target) (net.Conn, error) {
	return nil, link.ErrOffline
}

func (f *fixtureServices) Resolve(sb *GWSandbox, _ string) (*GWSandbox, error) { return sb, nil }
func (*fixtureServices) Activity(context.Context, string, string) (GuestActivity, error) {
	return GuestActivity{}, nil
}
func (f *fixtureServices) Application(ctx context.Context, sb *GWSandbox, port int) (string, error) {
	if a := sb.Endpoint(strconv.Itoa(port)); a != "" {
		return a, nil
	}
	return "127.0.0.1:" + strconv.Itoa(port), nil
}
func fixturePoolClient(baseURL, apiKey string) *GatewayClient {
	return NewPoolClient("local", apiKey, baseURL, http.DefaultTransport, &fixtureServices{})
}
func (g *GatewayClient) BaseURL() string { return g.controlURL }
func localID(native string) string       { return qualifiedGatewayID("local", native) }
func testNativeID(id string) string {
	native, err := base64.RawURLEncoding.DecodeString(strings.TrimPrefix(id, "gw_local_"))
	if err != nil {
		panic(err)
	}
	return string(native)
}

func (*fixtureServices) DialTurn(ctx context.Context, s *Sandbox, _ string) (net.Conn, error) {
	return (&net.Dialer{}).DialContext(ctx, "tcp", net.JoinHostPort(s.Host, strconv.Itoa(s.Port)))
}
