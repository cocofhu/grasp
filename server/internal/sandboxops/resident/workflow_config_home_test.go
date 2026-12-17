package resident

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/cocofhu/grasp/internal/agentcatalog"
	"github.com/cocofhu/grasp/internal/lang"
	"github.com/cocofhu/grasp/internal/modelrouting"
	"github.com/cocofhu/grasp/internal/models"
	"github.com/cocofhu/grasp/internal/runtime"
	sandbox "github.com/cocofhu/grasp/internal/sandboxgw"
)

// Session workflows share the Solo launcher. Workflow-only tools must survive
// both ways of reconnecting, including runs that supply no custom environment.
func TestWorkflowResidentConfigHomeParity(t *testing.T) {
	pinUmask(t)
	for _, tc := range []struct {
		name string
		env  []models.EnvEntry
	}{
		{"no overrides", nil},
		{"staging", []models.EnvEntry{
			{Key: runtime.EnvCodeBuddyRegion, Value: "staging"},
			{Key: "REVIEW_TARGET", Value: "frozen"},
			{Key: "GRASP_RUN_ID", Value: "spoof"},
			{Key: "RESERVED", Value: "override"},
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			checkWorkflowResidentConfigHome(t, tc.env)
		})
	}
}

func TestWorkflowConfigHomeImportsAgentsMD(t *testing.T) {
	pinUmask(t)
	db := newTestDB(t)
	run := models.Run{ID: "run-role", SessionID: "thread-role", ExecutionVersion: models.RunExecutionSession, Status: models.RunStatusRunning}
	if err := db.Create(&run).Error; err != nil {
		t.Fatal(err)
	}
	s := newSandboxService(t, db, &dockerState{})
	agent, ok := s.skills.Get("agentA")
	if !ok {
		t.Fatal("missing workflow agent")
	}
	if err := os.WriteFile(filepath.Join(s.skills.WorkDir(agent.Name), "AGENTS.md"), []byte("# Role\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	for backend, memory := range map[modelrouting.Backend]string{
		modelrouting.BackendClaudeCode: "CLAUDE.md",
		modelrouting.BackendCodeBuddy:  "CODEBUDDY.md",
		modelrouting.BackendCursor:     "",
	} {
		t.Run(string(backend), func(t *testing.T) {
			agent.AcpBackend = backend
			plan, err := s.prepareAgentContainer(agent.Name, run.SessionID, run.ID, "test", "workflow", nil, agent, agentContainerExtra{Resident: true, Language: lang.EN})
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = os.RemoveAll(plan.Spec.ConfigHome) })
			assertAgentsImport(t, plan.Spec.ConfigHome, memory)
		})
	}
}

func checkWorkflowResidentConfigHome(t *testing.T, env []models.EnvEntry) {
	t.Helper()
	db := newTestDB(t)
	run := models.Run{ID: "run-config", SessionID: "thread-config", ExecutionVersion: models.RunExecutionSession, SandboxEnv: env, Status: models.RunStatusRunning}
	if err := db.Create(&run).Error; err != nil {
		t.Fatal(err)
	}
	s := newSandboxService(t, db, &dockerState{})
	s.credentialKeys = func() map[string]struct{} { return map[string]struct{}{"RESERVED": {}} }
	s.modelBinding = func(string, *modelrouting.Binding) (modelrouting.Resolved, error) {
		return modelrouting.Resolved{
			Backend: modelrouting.BackendCodeBuddy, Binding: modelrouting.Binding{Kind: modelrouting.BindingPlatform, ModelID: "fixture-model", ToolSettings: modelrouting.ToolSettings{Site: "public"}},
			CredentialID: "fixture", Secret: "fake-model-key",
		}, nil
	}
	agent, ok := s.skills.Get("agentA")
	if !ok {
		t.Fatal("missing workflow agent")
	}
	agent.AcpBackend = modelrouting.BackendCodeBuddy
	agent.Env = map[string]string{"REVIEW_TARGET": "original"}
	platform := []sandbox.MCPServerSpec{{Name: agentcatalog.GraspToolMCP, URL: "https://control.example/mcp/runs/run-config"}}
	var launched string
	for _, extra := range []agentContainerExtra{{Resident: true, Language: lang.EN}, {Recovering: true, Language: lang.EN}} {
		plan, err := s.prepareAgentContainer(agent.Name, run.SessionID, run.ID, "test", "workflow", platform, agent, extra)
		if err != nil {
			t.Fatal(err)
		}
		home := plan.Spec.ConfigHome
		t.Cleanup(func() { _ = os.RemoveAll(home) })
		assertWorkflowResidentEnv(t, run, plan.Spec.Env, home)
		if launched == "" {
			launched = home
		} else {
			assertWorkflowConfigMatches(t, launched, home)
		}
	}
	adapter := sandboxLaunchAdapter{service: s}
	req, err := adapter.resolveReconnect(t.Context(), residentReconnectTarget{
		RunID: run.ID, Profile: agent.Name, Agent: agent, PlatformMCP: func() []sandbox.MCPServerSpec { return platform },
		Language: func() lang.Tag { return lang.EN },
	})
	if err != nil {
		t.Fatal(err)
	}
	home, err := req.BuildConfigHome(req.ResolvedMCP())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(home) })
	assertWorkflowConfigMatches(t, launched, home)
}

func assertWorkflowResidentEnv(t *testing.T, run models.Run, env map[string]string, home string) {
	t.Helper()
	target := "original"
	if len(run.SandboxEnv) > 0 {
		target = "frozen"
		if readSettingsJSON(t, home)["envRouteMode"] != "staging" {
			t.Fatal("missing staging route")
		}
	}
	if env["GRASP_RUN_ID"] != run.ID || env["RESERVED"] != "" || env["REVIEW_TARGET"] != target {
		t.Fatal("workflow variables lost their precedence or overwrote reserved keys")
	}
	rules, err := os.ReadFile(filepath.Join(home, "rules", "grasp-tool.md"))
	if err != nil {
		t.Fatal(err)
	}
	for _, tool := range []string{"node_complete", "list_run_history", "get_history_detail"} {
		if !strings.Contains(string(rules), tool) {
			t.Errorf("workflow config lost %s", tool)
		}
	}
}

func assertWorkflowConfigMatches(t *testing.T, want, got string) {
	t.Helper()
	if !reflect.DeepEqual(sandboxLaunchFiles(t, want), sandboxLaunchFiles(t, got)) {
		t.Fatal("workflow launch and restored configuration differ")
	}
}
