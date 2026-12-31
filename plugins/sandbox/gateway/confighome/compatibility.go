package confighome

import "github.com/cocofhu/grasp/plugins/agent/catalog/api/clicatalog"

type configHome struct {
	dir  string
	spec ConfigHomeSpec
}

// The overlay and the per-session MCP list are complete before these steps
// run. Only this disposable home may be edited, never the Agent checkout.
var homeCompatibility = clicatalog.CompatibilityChain[configHome]{
	{Apply: configHome.writeCommon},
	{Backend: clicatalog.BackendOpenCode, Apply: configHome.writeOpenCode},
	{Backend: clicatalog.BackendCodex, Apply: func(h configHome) error {
		return writeCodexMCPConfig(h.dir, h.spec.MCP)
	}},
	{Backend: clicatalog.BackendClaudeCode, Apply: importAgents("CLAUDE.md")},
	{Backend: clicatalog.BackendCodeBuddy, Apply: importAgents("CODEBUDDY.md")},
}

func (h configHome) writeCommon() error {
	if err := writeMCPJSON(h.dir, h.spec.MCP); err != nil {
		return err
	}
	if len(h.spec.Settings) > 0 {
		return writeMergedSettingsJSON(h.dir, h.spec.Settings)
	}
	return nil
}

func (h configHome) writeOpenCode() error {
	cfg := cloneMap(h.spec.OpenCodeConfig)
	if cfg == nil {
		cfg = map[string]any{"$schema": "https://opencode.ai/config.json"}
	}
	if servers := openCodeMCPServers(h.spec.MCP); len(servers) > 0 {
		cfg["mcp"] = servers
	}
	return writeMergedOpenCodeJSON(h.dir, cfg)
}
