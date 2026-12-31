// Package openapi assembles the API for a selected set of plugins.
// It is shared by product builds, browser type generation and route tests.
package openapi

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"gopkg.in/yaml.v3"

	"github.com/cocofhu/grasp/internal/buildmanifest"
)

type object = map[string]any

const (
	documentOwner = "http"

	sectionComponents    = "components"
	sectionPaths         = "paths"
	groupSchemas         = "schemas"
	groupResponses       = "responses"
	groupParameters      = "parameters"
	groupHeaders         = "headers"
	groupSecuritySchemes = "securitySchemes"
	groupRequestBodies   = "requestBodies"
	groupExamples        = "examples"
	groupLinks           = "links"
	groupCallbacks       = "callbacks"
	fieldSecurity        = "security"
	fieldReference       = "$ref"
)

type source struct {
	file, module, plugin string
	routes               map[string]bool
}

// Bundle holds the merged OpenAPI document and its method/path to module index.
type Bundle struct {
	Document   object
	Operations map[string][]string
	components map[string]string
	pathFiles  map[string]string
}

// RepositoryPlugins includes optional API owners outside the default product.
// Production builds continue to pass only their explicit selection to Read.
func RepositoryPlugins(root string) ([]buildmanifest.Plugin, error) {
	profile, err := buildmanifest.Read(root, buildmanifest.Default)
	if err != nil {
		return nil, err
	}
	manifests, err := filepath.Glob(filepath.Join(root, "plugins", "*", "plugin.yaml"))
	if err != nil {
		return nil, err
	}
	for _, file := range manifests {
		name := filepath.Base(filepath.Dir(file))
		if !slices.Contains(profile.Plugins, name) {
			profile.Plugins = append(profile.Plugins, name)
		}
	}
	return profile.LoadPlugins(root)
}

// Repository reads the complete, unprojected source contract for IDEs and CI.
func Repository(root string) (*Bundle, error) {
	plugins, err := RepositoryPlugins(root)
	if err != nil {
		return nil, err
	}
	bundle, err := Read(root, plugins)
	if err != nil {
		return nil, err
	}
	if err := bundle.resolve(false); err != nil {
		return nil, err
	}
	return bundle, nil
}

// Read only opens the selected plugin directories. Call Project after any
// product-specific schema refinements to resolve references and remove dead types.
func Read(root string, plugins []buildmanifest.Plugin) (*Bundle, error) {
	doc, err := read(filepath.Join(root, "plugins", documentOwner, "openapi", "document.yaml"))
	if err != nil {
		return nil, err
	}
	for _, key := range []string{sectionPaths, sectionComponents} {
		if _, ok := doc[key]; ok {
			return nil, fmt.Errorf("document.yaml must not contain %s", key)
		}
		doc[key] = object{}
	}
	b := &Bundle{Document: doc, components: map[string]string{}, pathFiles: map[string]string{}}
	origins := map[string]source{}
	routes := map[string]map[string]bool{}
	for _, plugin := range plugins {
		if plugin.Mount || len(plugin.Routes) > 0 {
			routes[plugin.Name] = map[string]bool{}
			for _, route := range plugin.Routes {
				routes[plugin.Name][ginParameter.ReplaceAllString(route, "{${1}}")] = true
			}
		}
		if err := b.addPlugin(root, plugin.Name, routes[plugin.Name], origins); err != nil {
			return nil, err
		}
	}
	b.Operations, err = operations(doc, origins)
	if err != nil {
		return nil, err
	}
	for _, name := range slices.Sorted(maps.Keys(routes)) {
		if len(routes[name]) != 0 {
			return nil, fmt.Errorf("plugin %s: unmatched plugin routes %v", name, slices.Sorted(maps.Keys(routes[name])))
		}
	}
	return b, nil
}

func (b *Bundle) merge(src source, section string, origins map[string]source) error {
	items, err := read(src.file)
	if err != nil {
		return err
	}
	target := b.Document[section].(object)
	if section == sectionComponents {
		switch src.module {
		case groupSchemas, groupResponses, groupParameters, groupHeaders,
			groupSecuritySchemes, groupRequestBodies, groupExamples, groupLinks, groupCallbacks:
		default:
			return fmt.Errorf("%s: invalid component group", src.file)
		}
		if target[src.module] == nil {
			target[src.module] = object{}
		}
		target = target[src.module].(object)
	}
	for _, key := range slices.Sorted(maps.Keys(items)) {
		if section == sectionPaths {
			if old, ok := origins[key]; ok {
				return fmt.Errorf("%s: duplicate OpenAPI path %q from %s", src.file, key, old.file)
			}
			origins[key] = src
			b.pathFiles[key] = src.file
		} else {
			ref := componentRef(src.module, key)
			if old, ok := b.components[ref]; ok {
				return fmt.Errorf("%s: duplicate OpenAPI component %q from %s", src.file, ref, old)
			}
			b.components[ref] = src.file
		}
		target[key] = items[key]
	}
	return nil
}

func read(file string) (object, error) {
	data, err := os.ReadFile(file)
	if err != nil {
		return nil, err
	}
	decoder := yaml.NewDecoder(bytes.NewReader(data))
	var out object
	if err = decoder.Decode(&out); err != nil {
		return nil, fmt.Errorf("%s: %w", file, err)
	}
	if err = decoder.Decode(new(any)); !errors.Is(err, io.EOF) || len(out) == 0 {
		return nil, fmt.Errorf("%s: expected one nonempty YAML object", file)
	}
	return out, nil
}

func (b *Bundle) addPlugin(root, name string, routes map[string]bool, origins map[string]source) error {
	dir := filepath.Join(root, "plugins", name, "openapi")
	if name != documentOwner {
		file := filepath.Join(dir, "document.yaml")
		if _, err := os.Stat(file); err == nil {
			return fmt.Errorf("%s: duplicate OpenAPI document, only HTTP owns the header", file)
		} else if !errors.Is(err, os.ErrNotExist) {
			return err
		}
	}
	for _, section := range []string{sectionPaths, sectionComponents} {
		files, err := filepath.Glob(filepath.Join(dir, section, "*.yaml"))
		if err != nil {
			return err
		}
		for _, file := range files {
			src := source{file: file, module: strings.TrimSuffix(filepath.Base(file), ".yaml"), plugin: name, routes: routes}
			if err := b.merge(src, section, origins); err != nil {
				return err
			}
		}
	}
	return nil
}
