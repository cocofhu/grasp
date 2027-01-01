package preview

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/cocofhu/grasp/plugins/agent/api/grants"
	toolapi "github.com/cocofhu/grasp/plugins/agent/api/tool"
	agentapi "github.com/cocofhu/grasp/plugins/agent/catalog/api"
	conversationapi "github.com/cocofhu/grasp/plugins/conversation/records/api"
	previewtypes "github.com/cocofhu/grasp/plugins/mcp/api/preview"
	mcp "github.com/cocofhu/grasp/plugins/mcp/host"
	"github.com/cocofhu/grasp/plugins/mcp/host/mcptest"
	sandboxrecord "github.com/cocofhu/grasp/plugins/sandbox/records/api/record"
	"github.com/cocofhu/grasp/plugins/sandbox/records/api/sandboxstate"
)

type registrationRuntime struct {
	name, up                                       string
	direct                                         bool
	probes, failProbes, detachChecks, detachProbes int
	detachOutput, listenOutput                     string
	detachErr, listenErr                           error
	shown                                          []string
}

func newRegistration(t *testing.T) (*Service, *registrationRuntime) {
	t.Helper()
	app := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	t.Cleanup(app.Close)
	rt := &registrationRuntime{name: "sb", up: app.Listener.Addr().String(), detachOutput: "OK pid=4242"}
	svc := New(newTestDB(t), rt, Options{
		Agents: rt,
		Allocation: func(context.Context, string, string) (conversationapi.ChatBinding, *sandboxrecord.Resident) {
			return conversationapi.ChatBinding{AgentName: "app"}, &sandboxrecord.Resident{Name: rt.name}
		},
	})
	return svc, rt
}

func (rt *registrationRuntime) Get(string) (agentapi.Agent, bool) {
	return agentapi.Agent{Capabilities: &grants.AgentCapabilities{Tools: []string{grants.ToolSetPreview}}}, rt.direct
}

func (rt *registrationRuntime) ConnectionID(name string) (string, error) {
	switch name {
	case "sb-unknown":
		return "", errors.New("unknown runner")
	case "sb-e2b", "sb-e2b-new":
		return "e2b", nil
	}
	return "", nil
}

func (rt *registrationRuntime) Status(context.Context, string) string {
	rt.probes++
	if rt.probes <= rt.failProbes {
		return ""
	}
	return string(sandboxstate.SandboxObservationRunning)
}

func (rt *registrationRuntime) ApplicationDialer(context.Context, string, int) (func(context.Context) (net.Conn, error), error) {
	if rt.up == "" {
		return nil, errors.New("offline")
	}
	addr := rt.up
	return func(ctx context.Context) (net.Conn, error) { return (&net.Dialer{}).DialContext(ctx, "tcp", addr) }, nil
}

func (rt *registrationRuntime) ExecScript(_ context.Context, _ string, _ time.Duration, _, script string) (string, error) {
	if strings.Contains(script, "ATTACHED pid=") {
		rt.detachChecks++
		rt.detachProbes = rt.probes
		return rt.detachOutput, rt.detachErr
	}
	return rt.listenOutput, rt.listenErr
}

func (rt *registrationRuntime) PrepareScript(_ context.Context, name string, timeout time.Duration, interpreter, script string) (func(context.Context) (string, error), error) {
	return func(ctx context.Context) (string, error) {
		return rt.ExecScript(ctx, name, timeout, interpreter, script)
	}, nil
}

func (rt *registrationRuntime) ShowPreviewOnDesktop(sandboxName string, port int, entry string) {
	rt.shown = append(rt.shown, fmt.Sprintf("%s:%d%s", sandboxName, port, entry))
}

func activePreviewOrFail(t *testing.T, svc *Service, sessionID string) previewtypes.PreviewPort {
	t.Helper()
	p, err := svc.ActivePreview(sessionID)
	if err != nil || p == nil {
		t.Fatalf("no active preview for %s: %v", sessionID, err)
	}
	return *p
}

func previewHost(t *testing.T, svc *Service) (*mcp.Host, string) {
	t.Helper()
	h := mcp.NewTransport()
	inputs := h.ToolInputs()
	inputs.Preview.SetPreview = svc.SetPreview
	if err := h.InstallTools(inputs); err != nil {
		t.Fatal(err)
	}
	token := mcptest.Grant(h, "r1")
	h.SetActiveSession("r1", &grants.AgentCapabilities{Tools: []string{grants.ToolSetPreview}})
	return h, token
}

func invokePreview(t *testing.T, h *mcp.Host, token string, args map[string]any) (string, bool) {
	t.Helper()
	return mcptest.Call(t, h, grants.ToolSetPreview, toolapi.Invocation{SessionID: "r1", Token: token, Arguments: args})
}
