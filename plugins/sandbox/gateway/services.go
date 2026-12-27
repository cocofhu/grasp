package gateway

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"net"
	"net/http"
	"os"
	"time"

	"github.com/cocofhu/grasp/link"
	"github.com/cocofhu/grasp/plugins/sandbox/records/api/sandboxstate"
)

// Each pool has a private transport. Never consult process proxies or put
// a pool's private roots into the trust store of another connection.
func controlTransport(caFile string) (*http.Transport, error) {
	dial := net.Dialer{Timeout: 5 * time.Second}
	transport := &http.Transport{
		DialContext: dial.DialContext, TLSHandshakeTimeout: 5 * time.Second,
		IdleConnTimeout: 60 * time.Second,
	}
	if caFile != "" {
		data, err := os.ReadFile(caFile)
		if err != nil {
			return nil, errors.New("cannot read ca_file")
		}
		roots := x509.NewCertPool()
		if !roots.AppendCertsFromPEM(data) {
			return nil, errors.New("invalid ca_file")
		}
		transport.TLSClientConfig = &tls.Config{RootCAs: roots, MinVersion: tls.VersionTLS12}
	}
	return transport, nil
}

// Open only the named service on the configured pool, never an address
// supplied by a workload or an inventory response.
func (g *GatewayClient) openService(ctx context.Context, native, binding string, t link.Target) (net.Conn, error) {
	transport, ok := g.http.Transport.(*http.Transport)
	if !ok {
		return nil, link.ErrOffline
	}
	return link.DialService(ctx, transport, g.controlURL+sandboxPath(native)+link.StreamSuffix, g.apiKey, binding, t)
}

// openRuntime ties a direct stream to the observed launch of a pool-qualified
// sandbox. The pool transport below this layer accepts an explicit binding,
// including for services whose lifetime is independent of the running guest.
func (g *GatewayClient) openRuntime(ctx context.Context, id, binding string, target link.Target) (net.Conn, error) {
	if g == nil || binding == "" {
		return nil, link.ErrOffline
	}
	client, native, err := g.resolveID(id)
	if err != nil {
		return nil, err
	}
	if client.services == nil {
		return nil, link.ErrOffline
	}
	return client.services.OpenStream(ctx, native, binding, target)
}

func (g *GatewayClient) observeRuntime(sb *GWSandbox) error {
	sb.Endpoints = nil
	if sb.Labels[gatewayBindingLabel] != g.id || sb.RuntimeBinding == "" {
		return fmt.Errorf("gateway %q: missing or mismatched runtime allocation", g.id)
	}
	if sb.WorkspaceRevision != "" && (sb.RunnerOnline || sb.WorkloadReleased || sb.Status != sandboxstate.SandboxGatewayRunning) {
		return errors.New("inconsistent workspace recovery status")
	}
	if sb.Status == sandboxstate.SandboxGatewayRunning && !sb.RunnerOnline {
		sb.RuntimeOffline = true
		sb.Status = sandboxstate.SandboxGatewayCreating
	}
	return nil
}

func (g *GatewayClient) Resolve(sb *GWSandbox, native string) (*GWSandbox, error) {
	if sb.Status != sandboxstate.SandboxGatewayRunning {
		return sb, nil
	}
	sb.Endpoints = make(map[string]string)
	for name, kind := range map[string]link.Service{"session": link.Session, "ide": link.IDE, "cdp": link.Browser, "novnc": link.Desktop} {
		address, err := g.bridge.listen(native, 0, sb.RuntimeBinding, link.Target{Service: kind})
		if err != nil {
			return nil, err
		}
		sb.Endpoints[name] = address
	}
	return sb, nil
}

func (g *GatewayClient) Application(_ context.Context, sb *GWSandbox, port int) (string, error) {
	client, native, err := g.resolveID(sb.ID)
	if err != nil {
		return "", err
	}
	if port <= 0 || port > 65535 || sb.Status != sandboxstate.SandboxGatewayRunning || !sb.RunnerOnline {
		return "", link.ErrService
	}
	target := link.Target{Service: link.Application, Port: uint16(port)}
	if !target.Valid() {
		return "", link.ErrService
	}
	return client.bridge.listen(native, port, sb.RuntimeBinding, target)
}
