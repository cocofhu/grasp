// Package api defines the Agent catalog data exchanged with other modules.
package api

import (
	"github.com/cocofhu/grasp/internal/agentcapabilities"
	"github.com/cocofhu/grasp/internal/clicatalog"
	"github.com/cocofhu/grasp/internal/lang"
	"github.com/cocofhu/grasp/internal/modelconfig/api/modelrouting"
)

// Agent is a reusable, user-defined Agent identity: a working directory (file
// tree) plus the MCP servers and environment variables it runs with.
type Agent struct {
	InheritModel       bool                       `json:"inheritModel"`
	ModelBinding       *modelrouting.AgentBinding `json:"modelBinding,omitempty"`
	Name               string                     `json:"name"`
	CredentialBindings map[string]*string         `json:"credentialBindings,omitempty"`
	// AcpBackend selects the ACP bridge (cursor | claude_code | codebuddy | trae | opencode | codex | deepseek_harness | kimi_code).
	// Required on save.
	AcpBackend clicatalog.Backend `json:"acpBackend"`
	// Language describes the Agent's workspace and sets its conversation language.
	Language string `json:"language,omitempty"`
	// Files is the agent's working directory, copied into ConfigRoot at run.
	Files []AgentFile `json:"files"`
	// MCP lists the MCP servers wired into the sandbox for this agent.
	MCP []MCPServer `json:"mcp"`
	// Env are environment variables injected into the sandbox for this agent.
	Env map[string]string `json:"env"`
	// Layout is the sandbox-injection layout (config root + workspace dir).
	// Always returned with defaults applied so callers can use it verbatim.
	Layout AgentLayout `json:"layout"`
	// Capabilities lists explicitly granted platform tools. An omitted list grants none.
	Capabilities *agentcapabilities.AgentCapabilities `json:"capabilities,omitempty"`
	// Icon is an optional linear identity mark. Nil means the Agent keeps the
	// initial letter. Emoji is not stored.
	Icon *AgentIcon `json:"icon,omitempty"`
}

// MCPServer describes one MCP server an agent can talk to. A server is either
// URL-based (streamable HTTP, optional headers) or command-based (stdio).
type MCPServer struct {
	Name    string            `json:"name"`
	URL     string            `json:"url,omitempty"`
	Headers map[string]string `json:"headers,omitempty"`
	Command string            `json:"command,omitempty"`
	Args    []string          `json:"args,omitempty"`
	Env     map[string]string `json:"env,omitempty"`
}

// AgentFile is one file in the agent's working directory (relative path +
// content). Paths use forward slashes and may be nested (e.g. rules/identity.md,
// skills/gitlab/SKILL.md).
type AgentFile struct {
	Path    string `json:"path"`
	Content string `json:"content"`
}

// FilePaths returns the workspace paths in file order.
func FilePaths(files []AgentFile) []string {
	paths := make([]string, len(files))
	for i := range files {
		paths[i] = files[i].Path
	}
	return paths
}

// AgentLayout is the sandbox-injection layout for an Agent: where, inside the
// sandbox container, the platform mounts this Agent's config and clones the
// repo. Persisted per-agent (agent.json) and consumed at sandbox creation —
// the executor drives the bind-mount target and WORKSPACE_DIR from these,
// instead of a hardcoded path. mcp.json / rules/ / skills/ live under
// ConfigRoot as protocol-fixed sub-paths (derived, not stored).
type AgentLayout struct {
	// ConfigRoot is the container path the Agent's working dir (rules/, skills/,
	// mcp.json) is RW-mounted at. Empty → DefaultConfigRoot.
	ConfigRoot string `json:"configRoot,omitempty"`
	// WorkspaceDir is the container path the repo is cloned into / code runs in
	// (WORKSPACE_DIR). Empty → DefaultWorkspaceDir.
	WorkspaceDir string `json:"workspaceDir,omitempty"`
}

// AgentIcon is one optional linear identity mark stored on an Agent.
// It records a built-in catalog id and one of eight colors. Emoji is not a field.
type AgentIcon struct {
	IconID string `json:"iconId"`
	Color  string `json:"color"`
}

// SharedAgentConfig is the installation-wide Agent baseline used as the extend layer
// at chat startup. Shape mirrors Agent without a Name.
// Empty config is valid.
type SharedAgentConfig struct {
	AcpBackend   clicatalog.Backend         `json:"acpBackend,omitempty"`
	ModelBinding *modelrouting.AgentBinding `json:"modelBinding,omitempty"`
	Files        []AgentFile                `json:"files"`
	MCP          []MCPServer                `json:"mcp"`
	Env          map[string]string          `json:"env"`
	Layout       AgentLayout                `json:"layout"`
}

// TeamRoleTemplate describes one built-in Agent template.
type TeamRoleTemplate struct {
	ID          string `json:"id"`
	EmbedName   string `json:"embedName"`
	RoleLabelZH string `json:"roleLabelZh"`
	// Capabilities is the template's declared capability set (from agent.json).
	Capabilities *agentcapabilities.AgentCapabilities `json:"capabilities,omitempty"`
}

// MCPPreset is one built-in MCP server template.
type MCPPreset struct {
	ID string `json:"id"`
	// RequiresDesktop marks presets that only work on the desktop image.
	RequiresDesktop bool      `json:"requiresDesktop"`
	Server          MCPServer `json:"server"`
}

// ImportZIPMode selects create vs overwrite semantics.
type ImportZIPMode string

const (
	ImportZIPCreate    ImportZIPMode = "create"
	ImportZIPOverwrite ImportZIPMode = "overwrite"
)

// ImportInstallationAgentsMode selects batch rename vs overwrite.
type ImportInstallationAgentsMode string

const (
	ImportInstallationAgentsRename    ImportInstallationAgentsMode = "rename"
	ImportInstallationAgentsOverwrite ImportInstallationAgentsMode = "overwrite"
)

// ImportInstallationAgentsResult is returned after a successful installation import.
type ImportInstallationAgentsResult struct {
	Created     []string          `json:"created,omitempty"`
	Overwritten []string          `json:"overwritten,omitempty"`
	Renamed     map[string]string `json:"renamed,omitempty"`
}

// DefaultAgentInstructions pairs an onboarding language with its built-in workspace instructions.
type DefaultAgentInstructions struct {
	Language lang.Tag
	Content  string
}
