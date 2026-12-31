package sandboxops

import (
	"os"
	"path/filepath"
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
				Files:   map[string]string{"AGENTS.md": "Role", "skills/review/SKILL.md": "Review"},
				Backend: backend, ModelBinding: &modelrouting.AgentBinding{Kind: modelrouting.BindingConfiguration, ConfigurationID: "test"},
			}})
			if launch != nil {
				t.Cleanup(func() {
					if err := os.RemoveAll(launch.Spec.ConfigHome); err != nil {
						t.Error(err)
					}
				})
			}
			if !selected[backend] {
				if err == nil || resolved || launch != nil {
					t.Fatal("unselected backend reached launch preparation")
				}
				return
			}
			if err != nil || !resolved || launch == nil || launch.Backend != backend || launch.Spec.Env["AGENT_PROVIDER"] != string(backend) {
				t.Fatalf("launcher did not prepare %q: %v", backend, err)
			}
			checkLaunchInstructions(t, backend, launch.Spec.ConfigHome)
		})
	}
}

func checkLaunchInstructions(t *testing.T, backend clicatalog.Backend, home string) {
	t.Helper()
	for client, file := range map[clicatalog.Backend]string{
		clicatalog.BackendClaudeCode: "CLAUDE.md",
		clicatalog.BackendCodeBuddy:  "CODEBUDDY.md",
	} {
		data, err := os.ReadFile(filepath.Join(home, file))
		if client != backend {
			if !os.IsNotExist(err) {
				t.Fatalf("unexpected %s for %s", file, backend)
			}
			continue
		}
		if err != nil || string(data) != "@AGENTS.md\n" {
			t.Fatalf("missing %s import for %s: %v", file, backend, err)
		}
	}
}
