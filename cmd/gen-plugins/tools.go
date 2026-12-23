package main

import (
	"fmt"
	"go/format"
	"strings"

	"github.com/cocofhu/grasp/internal/buildmanifest"
)

// renderTools projects only the selected owners. A grant does not become part
// of a preset unless its owner opted in explicitly.
func renderTools(plugins []buildmanifest.Plugin) ([]byte, []byte, error) {
	var names, presets []string
	groups := map[string][]string{}
	for _, p := range plugins {
		for _, tool := range p.Tools {
			names = append(names, tool.Name)
			if tool.Preset {
				presets = append(presets, tool.Name)
			}
			groups[tool.Group] = append(groups[tool.Group], tool.Name)
		}
	}
	var server, web strings.Builder
	fmt.Fprintf(&server, "%spackage grants\n\n", generated)
	for _, group := range []struct {
		name  string
		tools []string
	}{{"GrantableTools", names}, {"PresetTools", presets}} {
		fmt.Fprintf(&server, "func %s() []string { return []string{\n", group.name)
		for _, name := range group.tools {
			fmt.Fprintf(&server, "%q,\n", name)
		}
		server.WriteString("} }\n")
	}
	fmt.Fprintf(&web, "%sexport const TOOL_GROUPS = [\n", generated)
	for _, group := range []string{"collaboration", "conversation", "artifacts", "files"} {
		// Stable group keys keep the panel's icon contract independent of the build.
		fmt.Fprintf(&web, "  { key: '%s', tools: [%s] },\n", group, strings.Join(quoted(groups[group]), ", "))
	}
	web.WriteString("] as const\n")
	src, err := format.Source([]byte(server.String()))
	return src, []byte(web.String()), err
}

func quoted(names []string) []string {
	out := make([]string, len(names))
	for i, name := range names {
		out[i] = fmt.Sprintf("%q", name)
	}
	return out
}

// renderMCP directly imports selected contributors. The compiler checks the
// host against each owner's narrow interface. No registration runs via init.
func renderMCP(plugins []buildmanifest.Plugin, adapters map[string]*adapter) ([]byte, error) {
	var imports, calls, fields strings.Builder
	for _, p := range plugins {
		if len(p.Tools) == 0 {
			continue
		}
		alias := "tools" + serviceName(p.Name)
		fmt.Fprintf(&imports, "%s %q\n", alias, "github.com/cocofhu/grasp/plugins/"+p.Name+"/tools")
		fmt.Fprintf(&calls, "register(%q,%s.Bind(%s)", p.Name, alias, adapters[p.Name].args(&fields, p.Name, alias, "host"))
		for _, tool := range p.Tools {
			fmt.Fprintf(&calls, ",%q", tool.Name)
		}
		calls.WriteString(")\n")
	}
	var source strings.Builder
	fmt.Fprintf(&source, "%spackage mcp\nimport (\ntoolapi %q\n%s)\n", generated, "github.com/cocofhu/grasp/plugins/agent/api/tool", imports.String())
	fmt.Fprintf(&source, "type ToolInputs struct{\n%s}\nfunc selectedTools(host *Host,inputs ToolInputs,register func(toolapi.ProviderName,[]toolapi.Tool,...toolapi.ToolName)){\n%s}\n", fields.String(), calls.String())
	return format.Source([]byte(source.String()))
}
