package confighome

import (
	"encoding/json"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"strings"

	"github.com/pelletier/go-toml/v2"

	"github.com/cocofhu/grasp/internal/agentcapabilities"
)

// ConfigHomeSpec describes how to assemble a per-session config home (e.g.
// /root/.cursor, /root/.claude) for an ACP backend.
type ConfigHomeSpec struct {
	// BaseWorkDirSrc, when set, is copied first (installation-wide Agent directory).
	// Agent WorkDirSrc then overlays same-relative paths.
	BaseWorkDirSrc string
	// WorkDirSrc, when set, is the agent's working directory on the host
	// (<ProfilesRoot>/<agent>/workspace); its whole tree (rules/, skills/,
	// AGENTS.md, scripts, …) is copied verbatim into the config home.
	WorkDirSrc string
	// MCP are the MCP servers (from the Agent config, with the reserved
	// grasp-tool entry already resolved to its session-scoped URL+token by the
	// runtime) written into mcp.json.
	MCP []MCPServerSpec
	// OpenCode enables OpenCode-native MCP configuration. OpenCode does not read
	// mcp.json, so the same servers must also be translated into opencode.json.
	OpenCode bool
	// Codex writes the same managed MCP servers into its native config.toml.
	Codex bool
	// DeepSeekHarness folds alwaysApply rules into the global AGENTS.md that dsh
	// loads. The copied role files and complete skills tree remain intact.
	DeepSeekHarness bool
	// Settings, when non-nil, is written as settings.json under the config
	// home (CodeBuddy staging needs envRouteMode+endpoint here; BASE_URL alone
	// hits the wrong chat path).
	Settings map[string]any
	// OpenCodeConfig, when non-nil, is written as opencode.json if that file
	// is not already present (user-authored config wins).
	OpenCodeConfig map[string]any
}

// MCPServerSpec is one MCP server entry for mcp.json. URL-based (streamable
// HTTP, optional headers) or command-based (stdio).
type MCPServerSpec struct {
	Name    string
	URL     string
	Headers map[string]string
	Command string
	Args    []string
	Env     map[string]string
}

// Build materializes (rules/, commands/, skills/, mcp.json) to be
// RW bind-mounted into the sandbox at the agent's ConfigRoot, mirroring
// auto-coder's skill_store layout so the in-container ACP agent natively loads
// rules/skills and the Agent's declared MCP servers. Returns the host dir
// (caller removes it).
func Build(baseDir string, spec ConfigHomeSpec) (string, error) {
	if baseDir != "" {
		if err := os.MkdirAll(baseDir, 0o755); err != nil {
			return "", fmt.Errorf("create sandbox work dir %q: %w", baseDir, err)
		}
	}
	dir, err := os.MkdirTemp(baseDir, "grasp-acp-")
	if err != nil {
		return "", err
	}

	complete := false
	defer func() {
		if !complete {
			_ = os.RemoveAll(dir)
		}
	}()

	if err := writeConfigWorkspace(dir, spec); err != nil {
		return "", err
	}
	mcp := FollowBrowserMCP(spec.MCP)
	if err := writeMCPJSON(dir, mcp); err != nil {
		return "", err
	}
	if len(spec.Settings) > 0 {
		if err := writeMergedSettingsJSON(dir, spec.Settings); err != nil {
			return "", err
		}
	}
	if spec.OpenCode {
		openCodeConfig := cloneMap(spec.OpenCodeConfig)
		if openCodeConfig == nil {
			openCodeConfig = map[string]any{"$schema": "https://opencode.ai/config.json"}
		}
		if servers := openCodeMCPServers(mcp); len(servers) > 0 {
			openCodeConfig["mcp"] = servers
		}
		if err := writeMergedOpenCodeJSON(dir, openCodeConfig); err != nil {
			return "", err
		}
	}
	if spec.Codex {
		if err := writeCodexMCPConfig(dir, mcp); err != nil {
			return "", err
		}
	}
	if spec.DeepSeekHarness {
		if err := writeDeepSeekInstructions(dir); err != nil {
			return "", err
		}
	}
	complete = true
	return dir, nil
}

func writeConfigWorkspace(dir string, spec ConfigHomeSpec) error {
	// The Agent overlays shared files. Only explicitly configured rules and
	// skills belong here, including files named base.md or grasp-tool.md.
	if spec.BaseWorkDirSrc != "" {
		if err := copyTree(spec.BaseWorkDirSrc, dir); err != nil {
			return err
		}
	}
	if spec.WorkDirSrc != "" {
		if err := copyTree(spec.WorkDirSrc, dir); err != nil {
			return err
		}
	}

	return nil
}

// A profile may have been saved with a previous session's transport. Never
// accept that token or endpoint from a file, even if the current grant is empty.
func dropSessionTransports(servers map[string]any, keepPolicy bool) bool {
	changed := false
	for name, raw := range servers {
		spec := asStringAnyMap(raw)
		url, _ := spec["url"].(string)
		if (name == agentcapabilities.GraspToolMCP && keepPolicy) || (!strings.EqualFold(strings.TrimSpace(name), agentcapabilities.GraspToolMCP) && !strings.Contains(url, "/mcp/sessions/")) {
			continue
		}
		delete(servers, name)
		changed = true
	}
	return changed
}

func writeMCPJSON(dir string, mcp []MCPServerSpec) error {
	path := filepath.Join(dir, "mcp.json")
	servers := map[string]any{}
	changed := false
	if data, err := os.ReadFile(path); err == nil {
		var existing struct {
			Servers map[string]any `json:"mcpServers"`
		}
		if json.Unmarshal(data, &existing) != nil {
			return fmt.Errorf("invalid agent mcp.json")
		}
		if existing.Servers != nil {
			servers = existing.Servers
			changed = dropSessionTransports(servers, false)
		}
	} else if !os.IsNotExist(err) {
		return err
	}

	for _, m := range mcp {
		if m.Name == "" {
			continue
		}
		entry := map[string]any{}
		if m.URL != "" {
			// Claude Code / CodeBuddy (--strict-mcp-config): a url without type is
			// treated as a broken stdio server and skipped. Cursor accepts url-only;
			// type:http is required for Claude-family HTTP/streamable-http MCP.
			entry["type"] = "http"
			entry["url"] = m.URL
			if len(m.Headers) > 0 {
				entry["headers"] = m.Headers
			}
		} else if m.Command != "" {
			entry["command"] = m.Command
			if len(m.Args) > 0 {
				entry["args"] = m.Args
			}
			if len(m.Env) > 0 {
				entry["env"] = m.Env
			}
		} else {
			continue
		}
		servers[m.Name] = entry
	}
	if len(servers) > 0 || changed {
		b, err := json.MarshalIndent(map[string]any{"mcpServers": servers}, "", "  ")
		if err != nil {
			return fmt.Errorf("marshal mcp.json: %w", err)
		}
		if err := os.WriteFile(path, b, 0o600); err != nil {
			return err
		}
		return os.Chmod(path, 0600)
	}
	return nil
}

func writeCodexMCPConfig(dir string, specs []MCPServerSpec) error {
	path := filepath.Join(dir, "config.toml")
	config := map[string]any{}
	if data, err := os.ReadFile(path); err == nil {
		if err := toml.Unmarshal(data, &config); err != nil {
			return fmt.Errorf("read existing Codex configuration: invalid TOML")
		}
	} else if !os.IsNotExist(err) {
		return fmt.Errorf("read existing Codex configuration: %w", err)
	}
	servers, _ := config["mcp_servers"].(map[string]any)
	if servers == nil {
		servers = map[string]any{}
	}
	granted := false
	for _, spec := range specs {
		if spec.Name == agentcapabilities.GraspToolMCP && spec.URL != "" {
			granted = true
		}
	}
	changed := dropSessionTransports(servers, granted)
	for _, spec := range specs {
		if spec.Name == "" {
			continue
		}
		if entry := codexServerEntry(servers[spec.Name], spec); entry != nil {
			servers[spec.Name] = entry
		}
	}
	if len(servers) == 0 && !changed {
		return nil
	}
	config["mcp_servers"] = servers
	data, err := toml.Marshal(config)
	if err != nil {
		return fmt.Errorf("encode Codex MCP configuration: %w", err)
	}
	if err := os.WriteFile(path, data, 0o600); err != nil {
		return fmt.Errorf("write Codex MCP configuration: %w", err)
	}
	// An overlaid user file may have broader permissions than a newly created
	// file. Managed HTTP authorization belongs only to this sandbox's user.
	if err := os.Chmod(path, 0o600); err != nil {
		return fmt.Errorf("protect Codex MCP configuration: %w", err)
	}
	return nil
}

func codexServerEntry(previous any, spec MCPServerSpec) map[string]any {
	entry, _ := previous.(map[string]any)
	entry = cloneMap(entry)
	if entry == nil {
		entry = map[string]any{}
	}
	// Keep the user's explicit tool policies and other native settings.
	// Every transport/auth field belongs to the newly resolved server, so
	// stale credentials or launch settings can never override this route.
	for _, key := range []string{"url", "command", "args", "env", "env_vars", "cwd", "experimental_environment", "environment_id", "auth", "bearer_token", "bearer_token_env_var", "http_headers", "env_http_headers", "http_headers_helper", "oauth", "oauth_resource", "scopes"} {
		delete(entry, key)
	}
	switch {
	case spec.URL != "":
		entry["url"] = spec.URL
		if len(spec.Headers) != 0 {
			entry["http_headers"] = spec.Headers
		}
	case spec.Command != "":
		entry["command"] = spec.Command
		if len(spec.Args) != 0 {
			entry["args"] = spec.Args
		}
		if len(spec.Env) != 0 {
			entry["env"] = spec.Env
		}
	default:
		return nil
	}
	return entry
}

// writeMergedSettingsJSON writes settings.json, merging platform Settings into an
// existing user-authored file (user keys win; nested maps merge recursively).
func writeMergedSettingsJSON(dir string, platform map[string]any) error {
	if len(platform) == 0 {
		return nil
	}
	path := filepath.Join(dir, "settings.json")
	merged := platform
	if b, err := os.ReadFile(path); err == nil {
		var user map[string]any
		if err := json.Unmarshal(b, &user); err != nil {
			return fmt.Errorf("decode existing settings.json: %w", err)
		}
		merged = mergeSettingsMaps(platform, user)
	} else if !os.IsNotExist(err) {
		return fmt.Errorf("read existing settings.json: %w", err)
	}
	b, err := json.MarshalIndent(merged, "", "  ")
	if err != nil {
		return fmt.Errorf("marshal settings.json: %w", err)
	}
	if err := os.WriteFile(path, b, 0600); err != nil {
		return err
	}
	return os.Chmod(path, 0600)
}

func writeMergedOpenCodeJSON(dir string, doc map[string]any) error {
	if len(doc) == 0 {
		return nil
	}
	path := filepath.Join(dir, "opencode.json")
	merged := doc
	if b, err := os.ReadFile(path); err == nil {
		var user map[string]any
		if err := json.Unmarshal(b, &user); err != nil {
			return fmt.Errorf("decode existing opencode.json: %w", err)
		}
		if entries, ok := user["mcp"].(map[string]any); ok {
			dropSessionTransports(entries, false)
		} else {
			delete(user, "mcp")
		}
		merged = mergeSettingsMaps(doc, user)
	} else if !os.IsNotExist(err) {
		return fmt.Errorf("read existing opencode.json: %w", err)
	}
	b, err := json.MarshalIndent(merged, "", "  ")
	if err != nil {
		return fmt.Errorf("marshal opencode.json: %w", err)
	}
	if err := os.WriteFile(path, b, 0600); err != nil {
		return err
	}
	return os.Chmod(path, 0600)
}

func openCodeMCPServers(specs []MCPServerSpec) map[string]any {
	servers := map[string]any{}
	for _, m := range specs {
		if m.Name == "" {
			continue
		}
		switch {
		case m.URL != "":
			entry := map[string]any{"type": "remote", "url": m.URL, "enabled": true}
			if len(m.Headers) > 0 {
				entry["headers"] = m.Headers
			}
			servers[m.Name] = entry
		case m.Command != "":
			command := append([]string{m.Command}, m.Args...)
			entry := map[string]any{"type": "local", "command": command, "enabled": true}
			if len(m.Env) > 0 {
				entry["environment"] = m.Env
			}
			servers[m.Name] = entry
		}
	}
	return servers
}

func cloneMap(in map[string]any) map[string]any {
	if len(in) == 0 {
		return nil
	}
	return maps.Clone(in)
}

func mergeSettingsMaps(platform, user map[string]any) map[string]any {
	out := make(map[string]any)
	maps.Copy(out, platform)
	for k, uv := range user {
		if pv, ok := out[k]; ok {
			pm := asStringAnyMap(pv)
			um := asStringAnyMap(uv)
			if pm != nil && um != nil {
				out[k] = mergeSettingsMaps(pm, um)
				continue
			}
		}
		out[k] = uv
	}
	return out
}

func asStringAnyMap(v any) map[string]any {
	switch m := v.(type) {
	case map[string]any:
		return m
	case map[string]string:
		out := make(map[string]any, len(m))
		for k, val := range m {
			out[k] = val
		}
		return out
	default:
		return nil
	}
}

// copyTree recursively copies the host directory src into dst.
func copyTree(src, dst string) error {
	return filepath.WalkDir(src, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			if os.IsNotExist(err) {
				return nil
			}
			return err
		}
		rel, err := filepath.Rel(src, p)
		if err != nil {
			return err
		}
		target := filepath.Join(dst, rel)
		if d.IsDir() {
			return os.MkdirAll(target, 0o755)
		}
		if !d.Type().IsRegular() {
			return fmt.Errorf("unsupported Agent file %q", rel)
		}
		b, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			return err
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		mode := fs.FileMode(0600)
		if info.Mode()&0111 != 0 {
			mode = 0700
		}
		if err := os.WriteFile(target, b, mode); err != nil {
			return err
		}
		return os.Chmod(target, mode)
	})
}
