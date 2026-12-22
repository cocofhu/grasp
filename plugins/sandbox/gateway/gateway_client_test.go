package gateway

import (
	"context"
	"encoding/base64"
	"net/http"
	"net/url"
	"strconv"
	"strings"
)

type fixtureControl string

func (base fixtureControl) RoundTrip(req *http.Request) (*http.Response, error) {
	r := req.Clone(req.Context())
	u, err := url.Parse(string(base))
	if err != nil {
		return nil, err
	}
	r.URL.Scheme = u.Scheme
	r.URL.Host = u.Host
	r.Host = u.Host
	return http.DefaultTransport.RoundTrip(r)
}

type fixtureServices struct{}

func (f *fixtureServices) Resolve(sb *GWSandbox, _ string) (*GWSandbox, error) { return sb, nil }
func (*fixtureServices) Activity(context.Context, string) (GuestActivity, error) {
	return GuestActivity{}, nil
}
func (f *fixtureServices) Application(ctx context.Context, sb *GWSandbox, port int) (string, error) {
	if a := sb.Endpoint(strconv.Itoa(port)); a != "" {
		return a, nil
	}
	return "127.0.0.1:" + strconv.Itoa(port), nil
}
func fixtureRunnerClient(baseURL, apiKey string) *GatewayClient {
	return NewRunnerClient("local", apiKey, fixtureControl(baseURL), &fixtureServices{})
}
func (g *GatewayClient) BaseURL() string { return string(g.http.Transport.(fixtureControl)) }
func localID(native string) string       { return qualifiedGatewayID("local", native) }
func testNativeID(id string) string {
	native, err := base64.RawURLEncoding.DecodeString(strings.TrimPrefix(id, "gw_local_"))
	if err != nil {
		panic(err)
	}
	return string(native)
}
