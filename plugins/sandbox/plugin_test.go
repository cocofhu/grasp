package sandbox

import (
	"path/filepath"
	"testing"
	"time"

	"github.com/cocofhu/grasp/internal/databasetest/objecttest"
	"github.com/cocofhu/grasp/kernel/registry"
	"github.com/cocofhu/grasp/plugins/agent/modelconfig/api/modelrouting"
	"github.com/cocofhu/grasp/plugins/sandbox/gateway"
	config "github.com/cocofhu/grasp/plugins/sandbox/settings"
)

type residentModels struct{}

func (residentModels) ResolveModelBinding(string, *modelrouting.AgentBinding) (modelrouting.Resolved, error) {
	return modelrouting.Resolved{}, nil
}

func TestOpenResidentsUsesStartupSettings(t *testing.T) {
	before := gateway.HomeBaseDir
	t.Cleanup(func() { gateway.HomeBaseDir = before })
	root := t.TempDir()
	cfg := config.Config{}
	cfg.Sandbox.SSHKeyPath = objecttest.SSHKey(t)
	cfg.Sandbox.WorkDir = root
	cfg.Sandbox.RuntimeBundle = filepath.Join(root, "missing.tgz")
	cfg.Sandbox.MaxSandboxes = 4
	cfg.Sandbox.IdleTTLMinutes = 17
	out, err := Register(registry.Env{}, Inputs{Config: cfg, Models: residentModels{}})
	if err != nil {
		t.Fatal(err)
	}
	if gateway.HomeBaseDir != before {
		t.Fatal("registration changed process defaults before startup")
	}
	if out.SSHSessions() != nil {
		t.Fatal("SSH sessions available before opening residents")
	}
	out.ConfigureGateway()
	if gateway.HomeBaseDir != root {
		t.Fatal("sandbox work directory was not installed")
	}
	client := &gateway.GatewayClient{}
	service := out.OpenResidents(client, "test")
	if out.SSHSessions() != service {
		t.Fatal("SSH sessions do not use the reconciled service")
	}
	if service.MaxSandboxes() != 4 || service.IdleTTL() != 17*time.Minute {
		t.Fatalf("resident policy: max=%d, idle=%v", service.MaxSandboxes(), service.IdleTTL())
	}
	manager := service.Manager()
	if manager.Gateway() != client || manager.Runtime().Path() != cfg.Sandbox.RuntimeBundle || manager.WorkspaceDir != "/root/workspace" {
		t.Fatal("manager does not use the installation gateway and runtime bundle")
	}
}
