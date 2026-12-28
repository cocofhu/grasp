package gateway

import (
	"context"
	"net"
	"time"

	"github.com/cocofhu/grasp/link"
	"github.com/cocofhu/grasp/plugins/sandbox/records/api/sandboxstate"
)

// Desktop observes the running launch without allocating local endpoints.
// The pool-qualified ID and binding must travel together for the viewer lifetime.
func (m *Manager) Desktop(ctx context.Context, id string) (string, error) {
	if m.gw == nil {
		return "", link.ErrOffline
	}
	sb, err := m.gw.Inspect(ctx, id)
	if err != nil {
		return "", err
	}
	if sb.ID != id || sb.Status != sandboxstate.SandboxGatewayRunning || !sb.RunnerOnline || sb.RuntimeBinding == "" || sb.WorkloadReleased || sb.WorkspaceRevision != "" {
		return "", link.ErrOffline
	}
	return sb.RuntimeBinding, nil
}

// OpenBrowser uses the same observed launch as the display. Discovery and
// WebSocket upgrade each need a separate stream to this fixed service.
func (m *Manager) OpenBrowser(ctx context.Context, id, binding string) (net.Conn, error) {
	return m.gw.openRuntime(ctx, id, binding, link.Target{Service: link.Browser})
}

// OpenDesktop opens one stream to the Runtime's fixed desktop service.
// A new observation must never redirect a pending screen or sound connection.
func (m *Manager) OpenDesktop(ctx context.Context, id, binding string) (net.Conn, error) {
	return m.gw.openRuntime(ctx, id, binding, link.Target{Service: link.Desktop})
}

// StartDesktop starts the display only inside this already running launch.
// Re-attaching by name here could run the script on a replacement workload.
func (m *Manager) StartDesktop(ctx context.Context, id, binding string) error {
	if m.gw == nil || binding == "" {
		return link.ErrOffline
	}
	sb := &Sandbox{ID: id, runtimeBinding: binding, mgr: m}
	_, err := sb.Exec(ctx, 90*time.Second, "/usr/local/bin/vnc-preview.sh")
	return err
}
