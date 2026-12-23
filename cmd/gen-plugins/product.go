package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"gopkg.in/yaml.v3"

	"github.com/cocofhu/grasp/internal/buildmanifest"
)

type product struct {
	ProductID string
	Plugins   []string
	Parts     map[string][]string
	Tools     []string
	Routes    []string
	Checks    string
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
	all, err := buildmanifest.Read(root, buildmanifest.Default)
	if err != nil {
		return err
	}
	declarations, err := all.LoadPlugins(root)
	if err != nil {
		return err
	}
	spec, err := readAPI(filepath.Join(root, "server/openapi"))
	if err != nil {
		return err
	}
	if err := p.project(spec, declarations); err != nil {
		return err
	}
	for name, content := range map[string]any{"profile.json": p, "openapi.json": spec} {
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

func readAPI(dir string) (object, error) {
	read := func(path string) (object, error) {
		data, err := os.ReadFile(path)
		if err != nil {
			return nil, err
		}
		var result object
		if err := yaml.Unmarshal(data, &result); err != nil {
			return nil, fmt.Errorf("parse %s: %w", path, err)
		}
		return result, nil
	}
	doc, err := read(filepath.Join(dir, "document.yaml"))
	if err != nil {
		return nil, err
	}
	components, err := read(filepath.Join(dir, "components.yaml"))
	if err != nil {
		return nil, err
	}
	files, err := filepath.Glob(filepath.Join(dir, "paths", "*.yaml"))
	if err != nil {
		return nil, err
	}
	paths := object{}
	for _, file := range files {
		items, err := read(file)
		if err != nil {
			return nil, err
		}
		for path, item := range items {
			if _, ok := paths[path]; ok {
				return nil, fmt.Errorf("duplicate OpenAPI path %q", path)
			}
			paths[path] = item
		}
	}
	doc["components"], doc["paths"] = components, paths
	return doc, nil
}

var routeParam = regexp.MustCompile("[*:](?:[a-zA-Z0-9_]+)")

func (p *product) project(doc object, owners []buildmanifest.Plugin) error {
	omit := map[string]bool{}
	for _, plugin := range owners {
		if slices.Contains(p.Plugins, plugin.Name) {
			continue
		}
		for _, route := range plugin.Routes {
			key := routeParam.ReplaceAllStringFunc(route, func(s string) string { return "{" + s[1:] + "}" })
			omit[key] = true
		}
	}
	paths, ok := doc["paths"].(object)
	if !ok {
		return fmt.Errorf("missing OpenAPI paths")
	}
	for path, raw := range paths {
		item, ok := raw.(object)
		if !ok {
			return fmt.Errorf("invalid OpenAPI item %s", path)
		}
		if !p.keepOperations(path, item, doc, omit) {
			delete(paths, path)
		}
	}
	if len(omit) > 0 {
		return fmt.Errorf("unmatched plugin routes %v", omit)
	}
	if !slices.Contains(p.Plugins, "page-harness") {
		delete(at(doc, "components", "responses"), "PageBridgeScript")
	}
	slices.Sort(p.Routes)
	return p.projectReferences(doc)
}

func (p *product) keepOperations(path string, item, doc object, omit map[string]bool) bool {
	keep := false
	for _, method := range []string{"get", "head", "post", "put", "delete", "patch", "options", "trace"} {
		op, exists := item[method].(object)
		if !exists {
			continue
		}
		key := strings.ToUpper(method) + " " + prefix(op, item, doc) + path
		if omit[key] {
			delete(item, method)
			delete(omit, key)
			continue
		}
		p.Routes = append(p.Routes, key)
		keep = true
	}
	extra, _ := item["x-oai-additionalOperations"].(object)
	for method, raw := range extra {
		op, _ := raw.(object)
		p.Routes = append(p.Routes, method+" "+prefix(op, item, doc)+path)
		keep = true
	}
	return keep
}

func prefix(levels ...object) string {
	for _, level := range levels {
		servers, _ := level["servers"].([]any)
		if len(servers) == 0 {
			continue
		}
		server, _ := servers[0].(object)
		url, _ := server["url"].(string)
		return strings.TrimSuffix(url, "/")
	}
	return ""
}
