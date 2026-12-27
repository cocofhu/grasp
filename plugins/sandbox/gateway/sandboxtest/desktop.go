package sandboxtest

import (
	"context"
	"net"
	"net/http"

	"github.com/cocofhu/grasp/link"
	"github.com/cocofhu/grasp/plugins/sandbox/gateway"
)

// DesktopClient adds one named display to the fixture's normal services.
func (fg *FakeGateway) DesktopClient(id, addr string) *gateway.GatewayClient {
	services := &desktopServices{fixtureServices: fixtureServices{owner: fg}, native: nativeID(id), addr: addr}
	return gateway.NewPoolClient("local", "", fg.Server.URL, http.DefaultTransport, services)
}

type desktopServices struct {
	fixtureServices
	native, addr string
}

func (s *desktopServices) OpenStream(ctx context.Context, native, binding string, target link.Target) (net.Conn, error) {
	if target != (link.Target{Service: link.Desktop}) {
		return s.fixtureServices.OpenStream(ctx, native, binding, target)
	}
	if native != s.native || !s.runningLaunch(binding) {
		return nil, link.ErrOffline
	}
	return (&net.Dialer{}).DialContext(ctx, "tcp", s.addr)
}

// Check the very same launch advertised by the control response.
func (s *desktopServices) runningLaunch(binding string) bool {
	s.owner.mu.Lock()
	defer s.owner.mu.Unlock()
	r := s.owner.recs[s.native]
	return r != nil && r.status == runningStatus && binding != "" && s.owner.dto(r)["runtimeBinding"] == binding
}
