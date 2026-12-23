package sandboxops

import (
	"os"
	"testing"

	"github.com/cocofhu/grasp/plugins/agent/catalog/api/clicatalog"
	"github.com/cocofhu/grasp/plugins/agent/modelconfig/api/modelrouting"
	"github.com/cocofhu/grasp/plugins/agent/modelconfig/api/toolpolicy"
)

func TestLaunchSelectedCodingTools(t *testing.T) {
	selected := map[clicatalog.Backend]bool{}
	for _, capability := range toolpolicy.Capabilities() {
		selected[capability.ToolID] = true
	}
	for _, backend := range clicatalog.Backends() {
		t.Run(string(backend), func(t *testing.T) {
			resolved := false
			launcher := Launcher{
				WorkDir:       func(string) string { return t.TempDir() },
				SharedWorkDir: func() string { return "" },
				InstallCodex: func(clicatalog.Backend, string, string, map[string]string) (string, string, error) {
					return "", "", nil
				},
				ModelBinding: func(name string, _ *modelrouting.AgentBinding) (modelrouting.Resolved, error) {
					resolved = true
					if name != string(backend) {
						t.Fatalf("resolved %q", name)
					}
					return modelrouting.Resolved{Backend: backend, Secret: "test-value",
						Binding: modelrouting.Binding{Kind: modelrouting.BindingPlatform, ModelID: "test-model"}}, nil
				},
			}
			launch, err := launcher.Prepare(LaunchRequest{Agent: LaunchAgent{
				Backend: backend, ModelBinding: &modelrouting.AgentBinding{Kind: modelrouting.BindingConfiguration, ConfigurationID: "test"},
			}})
			if launch != nil {
				defer os.RemoveAll(launch.Spec.ConfigHome)
			}
			if !selected[backend] {
				if err == nil || resolved || launch != nil {
					t.Fatal("unselected backend reached launch preparation")
				}
				return
			}
			if err != nil || !resolved || launch.Backend != backend || launch.Spec.Env["AGENT_PROVIDER"] != string(backend) {
				t.Fatalf("launcher did not prepare %q: %v", backend, err)
			}
		})
	}
}
