package resident

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/cocofhu/grasp/plugins/agent/catalog/agentcatalogtest"
	agentapi "github.com/cocofhu/grasp/plugins/agent/catalog/api"
	"github.com/cocofhu/grasp/plugins/agent/catalog/api/clicatalog"
	"github.com/cocofhu/grasp/plugins/agent/modelconfig/api/toolpolicy"
	"github.com/cocofhu/grasp/plugins/sandbox/gateway/sandboxtest"
	sandboxops "github.com/cocofhu/grasp/plugins/sandbox/manager"
)

func TestLaunchAgentSkillFolders(t *testing.T) {
	catalog := agentcatalogtest.New(t.TempDir())
	profile := agentapi.Agent{
		Name: "reviewer", AcpBackend: clicatalog.BackendCodex, ModelBinding: sandboxTestModelBinding(),
		Files: []agentapi.AgentFile{
			{Path: "AGENTS.md", Content: "local"},
			{Path: "skills/review/SKILL.md", Content: "review"},
			{Path: "skills/review/scripts/check.sh", Content: "check"},
			{Path: "rules/custom.md", Content: "custom"},
		},
	}
	if err := catalog.Save(agentapi.Agent{Name: "other", AcpBackend: clicatalog.BackendCodex, Files: []agentapi.AgentFile{{Path: "skills/deploy/SKILL.md", Content: "deploy"}}}); err != nil {
		t.Fatal(err)
	}
	if err := catalog.Save(profile); err != nil {
		t.Fatal(err)
	}
	profile, ok := catalog.Get(profile.Name)
	if !ok {
		t.Fatal("missing agent")
	}
	launcher := sandboxops.Launcher{
		ModelBinding: sandboxtest.ResolveFixtureModel,
		InstallCodex: func(clicatalog.Backend, string, string, map[string]string) (string, string, error) {
			return "", "", nil
		},
	}
	for _, capability := range toolpolicy.Capabilities() {
		t.Run(string(capability.ToolID), func(t *testing.T) {
			profile.AcpBackend = capability.ToolID
			input := launchAgentInput(profile)
			launch, err := launcher.Prepare(sandboxops.LaunchRequest{Agent: input})
			if err != nil {
				t.Fatal(err)
			}
			home := launch.Spec.ConfigHome
			t.Cleanup(func() {
				if err := os.RemoveAll(home); err != nil {
					t.Errorf("clean up launch directory: %v", err)
				}
			})
			for file, want := range map[string]string{
				"AGENTS.md": "local", "rules/custom.md": "custom",
				"skills/review/SKILL.md": "review", "skills/review/scripts/check.sh": "check",
			} {
				if body, err := os.ReadFile(filepath.Join(home, file)); err != nil || string(body) != want {
					t.Errorf("staged %s = %q, %v", file, body, err)
				}
			}
			if _, err := os.Stat(filepath.Join(home, "skills/deploy")); !os.IsNotExist(err) {
				t.Fatalf("unexpected disabled skill: %v", err)
			}
		})
	}
}
