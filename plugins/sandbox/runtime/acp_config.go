package runtime

import (
	"encoding/json"
	"strings"

	"github.com/cocofhu/grasp/plugins/sandbox/gateway"
)

// MergeEnvIntoTemplateVars copies base, then adds env keys that are not already
// present. Existing base keys (GRASP_*, vars.*, …) win. Env values are
// substituted against base only so ${vars.x} / ${GRASP_*} still resolve.
func MergeEnvIntoTemplateVars(base, env map[string]string) map[string]string {
	// Preallocate from one side only — avoid len(base)+len(env) (CodeQL go/allocation-size-overflow).
	out := make(map[string]string, len(base))
	for k, v := range base {
		out[k] = v
	}
	for k, v := range env {
		k = strings.TrimSpace(k)
		if k == "" {
			continue
		}
		if _, exists := out[k]; exists {
			continue
		}
		out[k] = SubstVars(v, base)
	}
	return out
}

// SubstVars replaces every ${name} in s with vars[name].
func SubstVars(s string, vars map[string]string) string {
	if s == "" {
		return s
	}
	for k, v := range vars {
		s = strings.ReplaceAll(s, "${"+k+"}", v)
	}
	return s
}

// SubstMap applies SubstVars to every value of m; empty m gives nil.
func SubstMap(m, vars map[string]string) map[string]string {
	if len(m) == 0 {
		return nil
	}
	out := make(map[string]string, len(m))
	for k, v := range m {
		out[k] = SubstVars(v, vars)
	}
	return out
}

// SubstSlice applies SubstVars to every item of s; empty s gives nil.
func SubstSlice(s []string, vars map[string]string) []string {
	if len(s) == 0 {
		return nil
	}
	out := make([]string, len(s))
	for i, v := range s {
		out[i] = SubstVars(v, vars)
	}
	return out
}

// MCPServersJSON builds the ACP session/new mcpServers array from resolved
// specs. Returns nil when no spec has a URL or command.
func MCPServersJSON(specs []gateway.MCPServerSpec) json.RawMessage {
	if len(specs) == 0 {
		return nil
	}
	servers := make([]map[string]any, 0, len(specs))
	for _, m := range gateway.FollowBrowserMCP(specs) {
		switch {
		case m.URL != "":
			// type:http required by Claude Code / CodeBuddy; url-only is skipped.
			entry := map[string]any{"name": m.Name, "type": "http", "url": m.URL}
			if len(m.Headers) > 0 {
				hs := make([]map[string]string, 0, len(m.Headers))
				for k, v := range m.Headers {
					hs = append(hs, map[string]string{"name": k, "value": v})
				}
				entry["headers"] = hs
			}
			servers = append(servers, entry)
		case m.Command != "":
			entry := map[string]any{"name": m.Name, "command": m.Command}
			if len(m.Args) > 0 {
				entry["args"] = m.Args
			}
			// ACP requires an array even when a stdio command needs no
			// environment. Some clients silently discard the entire entry otherwise.
			es := make([]map[string]string, 0, len(m.Env))
			for k, v := range m.Env {
				es = append(es, map[string]string{"name": k, "value": v})
			}
			entry["env"] = es
			servers = append(servers, entry)
		}
	}
	if len(servers) == 0 {
		return nil
	}
	b, _ := json.Marshal(servers)
	return b
}
