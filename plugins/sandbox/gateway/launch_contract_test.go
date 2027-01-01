//go:build gatewaycontract

package gateway

import (
	"net/http"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/cocofhu/grasp/plugins/sandbox/records/api/sandboxstate"
)

// Simulate only the Runtime connection. Use the real Manager, control client
// and readiness loop against the separate Gateway module's HTTP test server.
type readyRuntime struct{ fixtureServices }

func (*readyRuntime) Resolve(sb *GWSandbox, _ string) (*GWSandbox, error) {
	if sb.Status == sandboxstate.SandboxGatewayRunning && sb.RuntimeBinding != "" {
		sb.Endpoints = map[string]string{"session": "127.0.0.1:12345"}
	}
	return sb, nil
}

func TestLaunchAgainstGateway(t *testing.T) {
	url := os.Getenv("TEST_GATEWAY_URL")
	if url == "" {
		t.Fatal("run through TestManagerLaunchContract in the Gateway module")
	}
	client := NewPoolClient("local", "contract-pool", url, http.DefaultTransport, &readyRuntime{})
	cancel := os.Getenv("TEST_GATEWAY_CANCEL") == "true"
	timeout := 10 * time.Second
	if cancel {
		// WaitRunning always performs its first GET before checking the deadline.
		timeout = time.Nanosecond
	}
	manager := NewManager(client, ManagerOptions{InstallationID: testInstallationID, CreateTimeout: timeout})
	guest, err := manager.launchGuest(WithRequestID(t.Context(), os.Getenv("TEST_REQUEST_ID")), "ordinary", GWCreateRequest{}, "")
	if cancel {
		if guest != nil || err == nil || !strings.Contains(err.Error(), "not running after") || !strings.Contains(err.Error(), "status=creating") {
			t.Fatal("expected timeout while creating", err)
		}
		return
	}
	if err != nil || guest == nil || guest.Status != sandboxstate.SandboxGatewayRunning || guest.RuntimeBinding == "" || guest.Endpoint("session") == "" {
		t.Fatal("ordinary sandbox did not become usable", err)
	}
}
