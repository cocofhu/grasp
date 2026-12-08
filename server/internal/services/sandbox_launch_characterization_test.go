package services

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"testing"

	"github.com/cocofhu/grasp/internal/agentcatalog"
	agentapi "github.com/cocofhu/grasp/internal/agentcatalog/api"
	projectapi "github.com/cocofhu/grasp/internal/project/api"

	"github.com/cocofhu/grasp/internal/lang"
	"github.com/cocofhu/grasp/internal/models"
	sandbox "github.com/cocofhu/grasp/internal/sandboxgw"
)

type launchSnapshotFile struct {
	Path   string `json:"path"`
	Mode   string `json:"mode"`
	SHA256 string `json:"sha256"`
}

type launchSnapshot struct {
	Env          map[string]string       `json:"env"`
	Sources      map[string]string       `json:"sources"`
	MCP          []sandbox.MCPServerSpec `json:"mcp"`
	Git          []sandbox.GitCredential `json:"git"`
	ConfigRoot   string                  `json:"configRoot"`
	WorkspaceDir string                  `json:"workspaceDir"`
	ModelDigest  string                  `json:"modelDigest"`
	GitDigest    string                  `json:"gitDigest"`
	Language     lang.Tag                `json:"language"`
	Files        []launchSnapshotFile    `json:"configFiles"`
}

func sandboxLaunchFiles(t *testing.T, home string) []launchSnapshotFile {
	t.Helper()
	var files []launchSnapshotFile
	err := filepath.WalkDir(home, func(path string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() {
			return err
		}
		name, err := filepath.Rel(home, path)
		if err != nil {
			return err
		}
		body, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		info, err := entry.Info()
		if err != nil {
			return err
		}
		hash := sha256.Sum256(body)
		files = append(files, launchSnapshotFile{filepath.ToSlash(name), fmt.Sprintf("%04o", info.Mode().Perm()), hex.EncodeToString(hash[:])})
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return files
}

func TestSandboxLaunchPreparedSpec(t *testing.T) {
	s := newSandboxService(t, newTestDB(t), &dockerState{})
	agent, ok := s.skills.Get("agentA")
	if !ok {
		t.Fatal("missing launch fixture agent")
	}
	agent.Env = map[string]string{"FEATURE": "agent", "AGENT_ONLY": "yes", "DEMO_MCP_HEADER": "fixture"}
	agent.Layout.ConfigRoot, agent.Layout.WorkspaceDir = "/root/fixture-config", "/root/fixture-workspace"
	agent.MCP = []agentapi.MCPServer{
		{Name: "Grasp-Tool", URL: "https://unselected.example/mcp"},
		{Name: "Docs", URL: "https://docs.example/mcp", Headers: map[string]string{"X-Fixture": "${DEMO_MCP_HEADER}"}},
		{Name: "Local", Command: "fixture-command", Args: []string{"--first", "${AGENT_ONLY}"}, Env: map[string]string{"VALUE": "${DEMO_REFERENCE}"}},
		{Name: " docs ", URL: "https://duplicate.example/mcp"},
	}
	s.env = map[string]string{"FEATURE": "platform", "PLATFORM_ONLY": "keep"}
	s.credentialReferences = func() map[string]string { return map[string]string{"DEMO_REFERENCE": "template-only"} }
	s.project = serviceRepoLookup(projectapi.Project{ID: "docs", CredentialID: "gh", CommitName: "Fixture Author", CommitEmail: "author@example.invalid"})
	s.gitCredential = serviceGitValue
	repos := []models.SessionRepo{
		{ProjectID: "docs", RepoURL: "https://github.com/example/docs.git", RepoDirName: "docs", Branch: "stable"},
		{ProjectID: "docs", RepoURL: "https://github.com/example/duplicate.git", RepoDirName: "docs"},
	}
	platform := []sandbox.MCPServerSpec{{Name: agentcatalog.GraspToolMCP, URL: "https://control.example/mcp/runs/fixture"}}
	high, fast, empty := "high", "fast", ""
	cases := []struct {
		name string
		opts agentContainerExtra
	}{
		{name: "create"},
		{name: "recover", opts: agentContainerExtra{Recovering: true, InitialChatModel: "frozen", InitialChatReasoningEffort: &high, InitialChatServiceTier: &fast}},
		{name: "switch", opts: agentContainerExtra{InitialChatModel: "selected", InitialChatReasoningEffort: &empty, InitialChatServiceTier: &empty}},
	}
	snapshots := map[string]launchSnapshot{}
	for _, tc := range cases {
		var sources map[string]string
		opts := tc.opts
		opts.Language, opts.Repos = lang.EN, repos
		opts.OnEnv = func(keys map[string]string) { sources = keys }
		prepared, err := s.prepareAgentContainer(agent.Name, "thread", "run", "fixture-password", "fixture-launch", platform, agent, opts)
		if err != nil {
			t.Fatal(err)
		}
		home := prepared.Spec.ConfigHome
		t.Cleanup(func() { _ = os.RemoveAll(home) })
		snapshots[tc.name] = launchSnapshot{
			Env: prepared.Spec.Env, Sources: sources, MCP: prepared.MCP, Git: prepared.Spec.GitCredentials,
			ConfigRoot: prepared.Spec.ConfigRoot, WorkspaceDir: prepared.Spec.WorkspaceDir,
			ModelDigest: prepared.ModelFingerprint, GitDigest: gitBindingsFingerprint(prepared.Spec.GitCredentials),
			Language: prepared.Spec.Language, Files: sandboxLaunchFiles(t, home),
		}
	}
	body, err := json.MarshalIndent(snapshots, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	const path = "testdata/sandbox_launch_specs.json"
	want, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		want, err = os.ReadFile(filepath.Join("..", "sandboxops", "resident", path))
	}
	if err != nil {
		t.Fatal(err)
	}
	if string(want) != string(body)+"\n" {
		t.Fatalf("sandbox launch fixture changed:\n%s", body)
	}
}
