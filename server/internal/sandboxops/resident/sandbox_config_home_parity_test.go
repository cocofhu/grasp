package resident

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/cocofhu/grasp/internal/agentcatalog"
	"github.com/cocofhu/grasp/internal/agentcatalog/agentcatalogtest"
	agentapi "github.com/cocofhu/grasp/internal/agentcatalog/api"
	"github.com/cocofhu/grasp/internal/lang"
	"github.com/cocofhu/grasp/internal/modelrouting"
	"github.com/cocofhu/grasp/internal/runtime"
	sandbox "github.com/cocofhu/grasp/internal/sandboxgw"
)

func TestReconnectRebuildsLaunchConfigHome(t *testing.T) {
	pinUmask(t)
	s := newSandboxService(t, newTestDB(t), &dockerState{})
	shared := agentcatalogtest.NewShared(t.TempDir())
	if err := shared.Save(agentapi.SharedAgentConfig{Files: []agentapi.AgentFile{{Path: "skills/team/SKILL.md", Content: "team"}}}); err != nil {
		t.Fatal(err)
	}
	s.SetSharedAgent(shared)
	agent, ok := s.skills.Get("agentA")
	if !ok {
		t.Fatal("missing launch fixture agent")
	}
	agent.MCP = []agentapi.MCPServer{
		{Name: "Docs", URL: "https://docs.example/mcp"},
		{Name: " docs ", URL: "https://duplicate.example/mcp"},
	}
	platform := []sandbox.MCPServerSpec{{Name: agentcatalog.GraspToolMCP, URL: "https://control.example/mcp/runs/fixture"}}

	for _, language := range []lang.Tag{lang.ZH, lang.EN} {
		t.Run(string(language), func(t *testing.T) {
			launched, rebuilt := launchAndReconnectConfigHomes(t, s, agent, platform, language)
			want, got := sandboxLaunchFiles(t, launched), sandboxLaunchFiles(t, rebuilt)
			if !reflect.DeepEqual(got, want) {
				t.Fatalf("reconnect config home = %+v, launch config home = %+v", got, want)
			}
			assertSoloConfigHome(t, launched, want)
		})
	}
}

func TestReconnectKeepsCodeBuddyStagingSettings(t *testing.T) {
	pinUmask(t)
	s := newSandboxService(t, newTestDB(t), &dockerState{})
	s.modelBinding = func(string, *modelrouting.Binding) (modelrouting.Resolved, error) {
		return modelrouting.Resolved{
			Backend:      modelrouting.BackendCodeBuddy,
			Binding:      modelrouting.Binding{Kind: modelrouting.BindingPlatform, ModelID: "fixture-model", ToolSettings: modelrouting.ToolSettings{Site: "public"}},
			CredentialID: "codebuddy", Secret: "codebuddy-key",
		}, nil
	}
	shared := agentcatalogtest.NewShared(t.TempDir())
	if err := shared.Save(agentapi.SharedAgentConfig{Files: []agentapi.AgentFile{{Path: "settings.json", Content: `{"env":{"FEATURE":"shared"}}`}}}); err != nil {
		t.Fatal(err)
	}
	s.SetSharedAgent(shared)
	agent, ok := s.skills.Get("agentA")
	if !ok {
		t.Fatal("missing launch fixture agent")
	}
	agent.AcpBackend = modelrouting.BackendCodeBuddy
	agent.Env = map[string]string{runtime.EnvCodeBuddyRegion: "staging"}
	platform := []sandbox.MCPServerSpec{{Name: agentcatalog.GraspToolMCP, URL: "https://control.example/mcp/runs/fixture"}}

	launched, rebuilt := launchAndReconnectConfigHomes(t, s, agent, platform, lang.ZH)
	want, got := readSettingsJSON(t, launched), readSettingsJSON(t, rebuilt)
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("reconnect settings.json = %v, launch settings.json = %v", got, want)
	}
	env, _ := want["env"].(map[string]any)
	if want["envRouteMode"] != "staging" || want["endpoint"] == nil || env["FEATURE"] != "shared" {
		t.Fatalf("launch settings.json lost staging routing or shared values: %v", want)
	}
}

func TestResidentConfigHomeImportsAgentsMD(t *testing.T) {
	pinUmask(t)
	for backend, memory := range map[modelrouting.Backend]string{
		modelrouting.BackendClaudeCode: "CLAUDE.md",
		modelrouting.BackendCodeBuddy:  "CODEBUDDY.md",
		modelrouting.BackendCodex:      "",
	} {
		t.Run(string(backend), func(t *testing.T) {
			s := newSandboxService(t, newTestDB(t), &dockerState{})
			shared := agentcatalogtest.NewShared(t.TempDir())
			if err := shared.Save(agentapi.SharedAgentConfig{Files: []agentapi.AgentFile{{Path: "AGENTS.md", Content: "# Team role\n"}}}); err != nil {
				t.Fatal(err)
			}
			s.SetSharedAgent(shared)
			agent, ok := s.skills.Get("agentA")
			if !ok {
				t.Fatal("missing launch fixture agent")
			}
			agent.AcpBackend = backend

			launched, rebuilt := launchAndReconnectConfigHomes(t, s, agent, nil, lang.ZH)
			assertAgentsImport(t, launched, memory)
			assertAgentsImport(t, rebuilt, memory)
		})
	}
}

func assertAgentsImport(t *testing.T, home, memory string) {
	t.Helper()
	for _, name := range []string{"CLAUDE.md", "CODEBUDDY.md"} {
		b, err := os.ReadFile(filepath.Join(home, name))
		switch {
		case name == memory && (err != nil || string(b) != "@AGENTS.md\n"):
			t.Fatalf("%s = %q, %v; want the AGENTS.md import", name, b, err)
		case name != memory && !os.IsNotExist(err):
			t.Fatalf("unexpected %s: %q, %v", name, b, err)
		}
	}
}

func readSettingsJSON(t *testing.T, home string) map[string]any {
	t.Helper()
	body, err := os.ReadFile(filepath.Join(home, "settings.json"))
	if err != nil {
		t.Fatal(err)
	}
	var out map[string]any
	if err := json.Unmarshal(body, &out); err != nil {
		t.Fatal(err)
	}
	return out
}

// launchAndReconnectConfigHomes builds the config home through the launch
// path and through the reconnect path for the same Agent.
func launchAndReconnectConfigHomes(t *testing.T, s *Service, agent agentapi.Agent, platform []sandbox.MCPServerSpec, language lang.Tag) (launched, rebuilt string) {
	t.Helper()
	prepared, err := s.prepareAgentContainer(agent.Name, "thread", "run", "fixture-password", "fixture-launch", platform, agent, agentContainerExtra{Language: language})
	if err != nil {
		t.Fatal(err)
	}
	launched = prepared.Spec.ConfigHome
	t.Cleanup(func() { _ = os.RemoveAll(launched) })

	request := sandboxLaunchAdapter{service: s}.reconnectRequest(residentReconnectTarget{
		Profile: agent.Name, Agent: agent,
		PlatformMCP: func() []sandbox.MCPServerSpec { return platform },
		Language:    func() lang.Tag { return language },
	})
	specs := request.ResolvedMCP()
	if !reflect.DeepEqual(specs, prepared.MCP) {
		t.Fatalf("reconnect MCP = %+v, launch MCP = %+v", specs, prepared.MCP)
	}
	rebuilt, err = request.BuildConfigHome(specs)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(rebuilt) })
	return launched, rebuilt
}

func assertSoloConfigHome(t *testing.T, home string, files []launchSnapshotFile) {
	t.Helper()
	paths := map[string]bool{}
	for _, file := range files {
		paths[file.Path] = true
	}
	for _, path := range []string{"rules/grasp-tool.md", "skills/team/SKILL.md"} {
		if !paths[path] {
			t.Fatalf("launch config home misses %s: %+v", path, files)
		}
	}
	rule, err := os.ReadFile(filepath.Join(home, "rules", "grasp-tool.md"))
	if err != nil {
		t.Fatal(err)
	}
	for _, tool := range []string{"node_complete", "list_run_history", "get_history_detail"} {
		if strings.Contains(string(rule), tool) {
			t.Fatalf("Solo grasp-tool rule still names the workflow-only %s", tool)
		}
	}
}

func TestResidentConfigHomeSkipsGraspToolRuleWithoutPlatformMCP(t *testing.T) {
	s := newSandboxService(t, newTestDB(t), &dockerState{})
	agent, ok := s.skills.Get("agentA")
	if !ok {
		t.Fatal("missing launch fixture agent")
	}
	prepared, err := s.prepareAgentContainer(agent.Name, "thread", "run", "fixture-password", "fixture-launch", nil, agent, agentContainerExtra{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(prepared.Spec.ConfigHome) })
	if _, err := os.Stat(filepath.Join(prepared.Spec.ConfigHome, "rules", "grasp-tool.md")); !os.IsNotExist(err) {
		t.Fatalf("grasp-tool rule written without the platform MCP: %v", err)
	}
}
