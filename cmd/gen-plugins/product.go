package main

import (
	"encoding/json"
	"maps"
	"path/filepath"
	"slices"
	"strings"

	"github.com/cocofhu/grasp/internal/buildmanifest"
	"github.com/cocofhu/grasp/internal/openapi"
)

type product struct {
	ProductID string
	Plugins   []string
	Parts     map[string][]string
	Tools     []string
	Routes    []string
	Checks    string
}

func hasPlugin(plugins []buildmanifest.Plugin, name string) bool {
	return slices.ContainsFunc(plugins, func(p buildmanifest.Plugin) bool { return p.Name == name })
}

// The HTTP mounts, browser pages and published operations share this selection.
func embedEnabled(plugins []buildmanifest.Plugin) bool {
	return hasPlugin(plugins, webCarrier) && hasPlugin(plugins, "page-harness")
}

func writeProduct(root, profile, dir string) error {
	selected, err := buildmanifest.Read(root, profile)
	if err != nil {
		return err
	}
	active, err := selected.LoadPlugins(root)
	if err != nil {
		return err
	}
	id, err := productID(active, selected.CodingTools)
	if err != nil {
		return err
	}
	p := product{ProductID: id, Checks: selected.Checks, Parts: map[string][]string{}}
	for _, plugin := range active {
		p.Plugins = append(p.Plugins, plugin.Name)
		if len(plugin.Parts) > 0 {
			p.Parts[plugin.Name] = plugin.Parts
		}
		for _, tool := range plugin.Tools {
			p.Tools = append(p.Tools, tool.Name)
		}
	}
	contract, err := openapi.Read(root, active)
	if err != nil {
		return err
	}
	// Validate the owners' declarations before projecting the selected routes.
	p.selectPaths(at(contract.Document, "paths"), embedEnabled(active))
	contract.Operations, err = openapi.Operations(contract.Document)
	if err != nil {
		return err
	}
	p.Routes = slices.Sorted(maps.Keys(contract.Operations))
	if err := p.projectReferences(contract.Document); err != nil {
		return err
	}
	if err := contract.Project(); err != nil {
		return err
	}
	for name, content := range map[string]any{"profile.json": p, "openapi.json": contract.Document} {
		data, err := json.MarshalIndent(content, "", "  ")
		if err != nil {
			return err
		}
		if err := writeRegistry(filepath.Join(dir, name), append(data, '\n'), false); err != nil {
			return err
		}
	}
	return nil
}

type object = map[string]any

func (p product) selectPaths(paths object, embed bool) {
	if !embed {
		for path := range paths {
			if strings.HasPrefix(path, "/embed/sessions/") || strings.HasPrefix(path, "/embed-api/") ||
				path == "/conversations/{id}/embed-ticket" || path == "/mcp/sessions/{sessionId}/embed-origin" {
				delete(paths, path)
			}
		}
	}
	if !slices.Contains(p.Parts["reference"], artifactPlugin) {
		delete(paths, "/mcp/sessions/{sessionId}/references/{refId}")
	}
}
