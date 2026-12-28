package sandboxtest

import (
	"crypto/rand"
	"net"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/cocofhu/grasp/link"
	"github.com/cocofhu/grasp/plugins/sandbox/gateway"
	"github.com/cocofhu/grasp/plugins/sandbox/settings"
)

// DesktopClient exercises the production pool, launch observation and
// authenticated stream upgrade. Only the two guest services are substituted.
func (fg *FakeGateway) DesktopClient(t *testing.T, id, display, browser string) *gateway.GatewayClient {
	t.Helper()
	key := rand.Text() + rand.Text()
	native := nativeID(id)
	control := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer "+key {
			http.Error(w, "denied", http.StatusUnauthorized)
			return
		}
		if r.URL.Path != "/api/v1/sandboxes/"+native+link.StreamSuffix {
			fg.handle(w, r)
			return
		}
		fg.mu.Lock()
		var binding string
		if rec := fg.recs[native]; rec != nil && rec.status == runningStatus {
			binding = fg.RuntimeBinding
		}
		fg.mu.Unlock()
		link.ServeStream(t.Context(), w, r, binding, func(open link.OpenRequest) (net.Conn, error) {
			var addr string
			switch open.Target {
			case link.Target{Service: link.Desktop}:
				addr = display
			case link.Target{Service: link.Browser}:
				addr = browser
			default:
				return nil, link.ErrService
			}
			return (&net.Dialer{}).DialContext(r.Context(), "tcp", addr)
		})
	}))
	t.Cleanup(control.Close)
	client, err := gateway.NewConfiguredGatewayClient(settings.SandboxConfig{Pools: []settings.PoolConfig{
		{ID: "local", ControlURL: control.URL, APIKey: key},
	}})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = client.Close() })
	return client
}
