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
			for client, file := range map[clicatalog.Backend]string{
				clicatalog.BackendClaudeCode: "CLAUDE.md",
				clicatalog.BackendCodeBuddy:  "CODEBUDDY.md",
			} {
				data, readErr := os.ReadFile(filepath.Join(launch.Spec.ConfigHome, file))
				if client == backend {
					if readErr != nil || string(data) != "@AGENTS.md\n" {
						t.Fatalf("missing %s import for %s: %v", file, backend, readErr)
					}
				} else if !os.IsNotExist(readErr) {
					t.Fatalf("unexpected %s for %s", file, backend)
				}
			}
		})
	}
}
