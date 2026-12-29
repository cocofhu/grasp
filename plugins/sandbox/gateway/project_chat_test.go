package gateway

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// Providers may cache their tool list at process startup. The binding must
// remain stable on reconnect and change on revocation, independent of secrets.
func TestChatBindingIdentifiesTheEffectiveToolSet(t *testing.T) {
	grants := []string{"workspace_create", "agent_handoff"}
	servers := json.RawMessage(`[{"name":"session","headers":{"Authorization":"private-value"}}]`)
	config := func(mcp json.RawMessage, tools []string) []byte {
		t.Helper()
		payload, err := makeChatConfig(Spec{}, "/workspace", mcp, tools)
		if err != nil {
			t.Fatal(err)
		}
		return payload
	}
	a := config(servers, grants)
	if !slices.Equal(grants, []string{"workspace_create", "agent_handoff"}) {
		t.Fatal("mutated agent grants")
	}
	if !bytes.Equal(a, config(servers, []string{"agent_handoff", "workspace_create", "agent_handoff"})) {
		t.Fatal("reordered grants would replace an unchanged CLI")
	}
	if bytes.Equal(a, config(servers, grants[1:])) || bytes.Equal(a, config(json.RawMessage("[]"), grants)) {
		t.Fatal("changed grants or servers would reuse a stale CLI")
	}
	if bytes.Contains(a, []byte("private-value")) || bytes.Contains(a, []byte("workspace_create")) {
		t.Fatal("the grant fingerprint copied tool names or credentials into chat launch data")
	}
}

func TestProjectChatIdlePolicyBelongsToSupervisor(t *testing.T) {
	spec := Spec{Env: map[string]string{"SANDBOX_CHAT_IDLE_TIMEOUT": "15m", "SANDBOX_MAX_CHATS": "1"}}
	project := spec.ForProject()
	if project.Env["SANDBOX_CHAT_IDLE_TIMEOUT"] != "15m" || project.Env["SANDBOX_MAX_CHATS"] != "" {
		t.Fatal("project lost its idle policy or inherited the standalone tab limit")
	}
	payload, err := makeChatConfig(spec, "/workspace", nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(payload, []byte("SANDBOX_CHAT_IDLE_TIMEOUT")) || bytes.Contains(payload, []byte("SANDBOX_MAX_CHATS")) {
		t.Fatal("supervisor policy leaked into the worker binding")
	}
}

func TestProjectChatCredentialsStayInOnePrivateHome(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "tool"), []byte("executable"), 0700); err != nil {
		t.Fatal(err)
	}
	spec := Spec{ConfigRoot: "/root/.codex", ConfigHome: dir, Env: map[string]string{
		BridgePasswordEnv: "management", "GRASP_RUNTIME_URL": "private-inject", "AGENT_PROVIDER": "codex", "AGENT_KEY": "one-only", "GIT_REPOS": "checkout",
	}}
	base := spec.ForProject()
	if base.ConfigRoot != "" || base.ConfigHome != "" || base.Env["AGENT_KEY"] != "" || base.Env["AGENT_PROVIDER"] != "" || base.Env["GIT_REPOS"] != "checkout" {
		t.Fatal("project carried session configuration")
	}
	payload, err := makeChatConfig(spec, "/workspace", nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	var c chatConfig
	if err = json.Unmarshal(payload, &c); err != nil {
		t.Fatal(err)
	}
	if c.Env["AGENT_KEY"] != "one-only" || c.Env[BridgePasswordEnv] != "" || c.Env["GRASP_RUNTIME_URL"] != "" || c.Env["GIT_REPOS"] != "" || len(c.Files) != 1 || !c.Files[0].Exec {
		t.Fatal("incorrect chat isolation")
	}
	if ChatConfigRoot("a", spec.ConfigRoot) != "/root/.grasp/chats/a/.codex" || ChatConfigRoot("a", "../b") != "" || ChatConfigRoot("default", spec.ConfigRoot) != "" {
		t.Fatal("invalid credential refresh target")
	}
	if err = os.Symlink(filepath.Join(dir, "tool"), filepath.Join(dir, "link")); err != nil {
		t.Fatal(err)
	}
	sb := Sandbox{WorkspaceDir: "/workspace"}
	if _, err := sb.OpenChat(t.Context(), "mine", spec, "", nil, nil); err == nil || !strings.Contains(err.Error(), "configuration entry") {
		t.Fatalf("followed a link in chat configuration: %v", err)
	}
	if _, err := sb.OpenChat(t.Context(), "mine", Spec{}, "", json.RawMessage("{"), nil); err == nil {
		t.Fatal("invalid MCP payload accepted")
	}
	if _, err := sb.OpenChat(t.Context(), "default", Spec{}, "", nil, nil); err == nil {
		t.Fatal("accepted default chat binding")
	}
}
