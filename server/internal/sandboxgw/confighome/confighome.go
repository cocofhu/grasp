package confighome

import (
	"embed"
	"encoding/json"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/pelletier/go-toml/v2"

	"github.com/cocofhu/grasp/internal/lang"
)

//go:embed skills_embed
var skillAssets embed.FS

// ConfigHomeSpec describes how to assemble a per-node config home (e.g.
// /root/.cursor, /root/.claude) for an ACP backend.
type ConfigHomeSpec struct {
	// BaseWorkDirSrc, when set, is copied first (workspace shared Agent directory).
	// Agent WorkDirSrc then overlays same-relative paths.
	BaseWorkDirSrc string
	// WorkDirSrc, when set, is the agent's working directory on the host
	// (<ProfilesRoot>/<agent>/workspace); its whole tree (rules/, skills/,
	// AGENTS.md, scripts, …) is copied verbatim into the config home.
	WorkDirSrc string
	// EmbeddedSkills lists platform skill directories (under skills_embed/,
	// e.g. "skills/live-variants") copied into the config home. They land
	// after the agent workspace, so the platform copy wins on a name clash.
	EmbeddedSkills []string
	// Language selects the platform rules and skills; empty means Chinese.
	Language lang.Tag
	// IncludeGraspTool writes the grasp-tool convention rule. Only set
	// when the Agent has opted into the grasp-tool MCP (convention-first):
	// the platform never auto-injects it.
	IncludeGraspTool bool
	// OmitOutcomeRule strips the completion-mark section from grasp-tool.md.
	// Used for clarify Agents so the always-on rule file never names the
	// outcome tool; the confirm turn introduces it instead.
	OmitOutcomeRule bool
	// OmitWorkflowHistoryRule drops the pointer to the workflow-only run
	// history tools from grasp-tool.md. Solo does not list those tools.
	OmitWorkflowHistoryRule bool
	// MCP are the MCP servers (from the Agent config, with the reserved
	// grasp-tool entry already resolved to its run-scoped URL+token by the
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
	// MemoryFile names the user memory file of a tool that does not read a
	// user-level AGENTS.md (CLAUDE.md for Claude Code, CODEBUDDY.md for
	// CodeBuddy). It gains an @AGENTS.md import, which the CLI expands before
	// the first model request.
	MemoryFile string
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
	if spec.MemoryFile != "" {
		if err := writeAgentsImport(dir, spec.MemoryFile); err != nil {
			return "", err
		}
	}
	complete = true
	return dir, nil
}

func writeConfigWorkspace(dir string, spec ConfigHomeSpec) error {
	// First lay down workspace-shared workspace (extend), then agent workspace
	// (overlay). The embedded base rules + mcp.json layer on top so they can't
	// be silently dropped by the agent.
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

	if err := os.MkdirAll(filepath.Join(dir, "rules"), 0o755); err != nil {
		return err
	}
	// Always-on base rule; grasp-tool rule only when the Agent opted in.
	embedded := []string{"rules/base.md"}
	if spec.IncludeGraspTool {
		embedded = append(embedded, "rules/grasp-tool.md")
	}
	assets := embeddedRoot(spec.Language)
	for _, name := range embedded {
		b, err := skillAssets.ReadFile(assets + "/" + name)
		if err != nil {
			return fmt.Errorf("resolve platform rule %s: %w", name, err)
		}
		if spec.OmitOutcomeRule && name == "rules/grasp-tool.md" {
			b = stripOutcomeRuleSection(spec.Language, b)
		}
		if spec.OmitWorkflowHistoryRule && name == "rules/grasp-tool.md" {
			b = stripWorkflowHistoryRule(spec.Language, b)
		}
		if err := os.WriteFile(filepath.Join(dir, name), b, 0o644); err != nil {
			return err
		}
	}

	for _, rel := range spec.EmbeddedSkills {
		if err := copyEmbeddedDir(assets, rel, dir); err != nil {
			return fmt.Errorf("embed platform skill %s: %w", rel, err)
		}
	}

	return nil
}

func writeMCPJSON(dir string, mcp []MCPServerSpec) error {
	servers := map[string]any{}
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
	if len(servers) > 0 {
		b, err := json.MarshalIndent(map[string]any{"mcpServers": servers}, "", "  ")
		if err != nil {
			return fmt.Errorf("marshal mcp.json: %w", err)
		}
		if err := os.WriteFile(filepath.Join(dir, "mcp.json"), b, 0o644); err != nil {
			return err
		}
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
	for _, spec := range specs {
		if spec.Name == "" {
			continue
		}
		entry, _ := servers[spec.Name].(map[string]any)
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
			continue
		}
		servers[spec.Name] = entry
	}
	if len(servers) == 0 {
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
	return os.WriteFile(path, b, 0o644)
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
		// User-authored values win, while platform MCP entries not mentioned
		// by the user remain injected.
		merged = mergeSettingsMaps(doc, user)
	} else if !os.IsNotExist(err) {
		return fmt.Errorf("read existing opencode.json: %w", err)
	}
	b, err := json.MarshalIndent(merged, "", "  ")
	if err != nil {
		return fmt.Errorf("marshal opencode.json: %w", err)
	}
	return os.WriteFile(path, b, 0o644)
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
	out := make(map[string]any, len(in))
	for k, v := range in {
		out[k] = v
	}
	return out
}

func mergeSettingsMaps(platform, user map[string]any) map[string]any {
	out := make(map[string]any)
	for k, v := range platform {
		out[k] = v
	}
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

// embeddedRoot is where a language's platform rules and skills live: the
// Chinese originals at the root, translations under their language tag with
// the same relative paths.
func embeddedRoot(l lang.Tag) string {
	if l = lang.OrDefault(l); l != lang.ZH {
		return "skills_embed/" + string(l)
	}
	return "skills_embed"
}

//go:embed config_rules/outcome-heading.zh-CN.txt
var chineseOutcomeRuleHeading string

// outcomeRuleHeadings open the completion-mark section of grasp-tool.md.
var outcomeRuleHeadings = map[lang.Tag]string{
	lang.ZH: chineseOutcomeRuleHeading,
	lang.EN: "## Completion mark",
}

//go:embed config_rules/workflow-history.zh-CN.txt
var chineseWorkflowHistoryRule string

// workflowHistoryRules are the grasp-tool.md sentences that point to
// list_run_history / get_history_detail.
var workflowHistoryRules = map[lang.Tag]string{
	lang.ZH: strings.TrimSpace(chineseWorkflowHistoryRule),
	lang.EN: "Workflow execution history still uses `list_run_history` / `get_history_detail`.",
}

// stripWorkflowHistoryRule removes the workflow history sentence together
// with the space that separates it from the previous sentence.
func stripWorkflowHistoryRule(l lang.Tag, b []byte) []byte {
	sentence := workflowHistoryRules[lang.OrDefault(l)]
	s := string(b)
	if strings.Contains(s, " "+sentence) {
		return []byte(strings.Replace(s, " "+sentence, "", 1))
	}
	return []byte(strings.Replace(s, sentence, "", 1))
}

// stripOutcomeRuleSection removes the completion-mark section from
// grasp-tool.md so a clarify Agent never sees the outcome tool name in
// always-on rules.
func stripOutcomeRuleSection(l lang.Tag, b []byte) []byte {
	heading := outcomeRuleHeadings[lang.OrDefault(l)]
	s := string(b)
	i := strings.Index(s, heading)
	if i < 0 {
		return b
	}
	rest := s[i+len(heading):]
	next := strings.Index(rest, "\n## ")
	if next < 0 {
		return []byte(strings.TrimRight(s[:i], "\n") + "\n")
	}
	return []byte(s[:i] + rest[next+1:])
}

// copyEmbeddedDir copies <assets>/<rel> (a directory) to dst/<rel>,
// replacing whatever the agent workspace put there.
func copyEmbeddedDir(assets, rel, dst string) error {
	rel = filepath.ToSlash(filepath.Clean(rel))
	if rel == "." || strings.HasPrefix(rel, "../") || filepath.IsAbs(rel) {
		return fmt.Errorf("invalid embedded path %q", rel)
	}
	root := assets + "/" + rel
	if _, err := fs.ReadDir(skillAssets, root); err != nil {
		return err
	}
	target := filepath.Join(dst, filepath.FromSlash(rel))
	if err := os.RemoveAll(target); err != nil {
		return err
	}
	return fs.WalkDir(skillAssets, root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		out := filepath.Join(target, filepath.FromSlash(strings.TrimPrefix(p, root)))
		if d.IsDir() {
			return os.MkdirAll(out, 0o755)
		}
		b, err := skillAssets.ReadFile(p)
		if err != nil {
			return err
		}
		return os.WriteFile(out, b, 0o644)
	})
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
		// The sync marker describes the completed overlay. Never accept an
		// ownership claim copied in from an Agent or shared workspace.
		if rel == AgentsImportState {
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		target := filepath.Join(dst, rel)
		if d.IsDir() {
			return os.MkdirAll(target, 0o755)
		}
		b, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			return err
		}
		return os.WriteFile(target, b, 0o644)
	})
}
