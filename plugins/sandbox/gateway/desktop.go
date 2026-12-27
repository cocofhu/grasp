package gateway

import (
	"context"
	"net"
	"time"

	"github.com/cocofhu/grasp/link"
	"github.com/cocofhu/grasp/plugins/sandbox/records/api/sandboxstate"
)

// Desktop returns the CDP adapter and launch from a single observation.
// The pool-qualified ID and binding must travel together for the viewer lifetime.
func (m *Manager) Desktop(ctx context.Context, id string) (cdp, binding string, err error) {
	if m.gw == nil {
		return "", "", link.ErrOffline
	}
	sb, err := m.gw.Get(ctx, id)
	if err != nil {
		return "", "", err
	}
	if sb.ID != id || sb.Status != sandboxstate.SandboxGatewayRunning || sb.RuntimeBinding == "" || sb.WorkloadReleased || sb.WorkspaceRevision != "" {
		return "", "", link.ErrOffline
	}
	return sb.Endpoint("cdp"), sb.RuntimeBinding, nil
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
