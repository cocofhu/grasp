package main

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/cocofhu/grasp/internal/buildmanifest"
)

const webCarrier = "web"

// Browser contributions are independent of the Go registration phase.
// The web carrier serves the app. A headless build imports no UI code.
func renderWeb(root string, plugins []buildmanifest.Plugin) ([]byte, error) {
	var source, body strings.Builder
	source.WriteString(generated)
	source.WriteString("import { createFeatureRegistry } from './api/registry'\n")
	if slices.ContainsFunc(plugins, func(p buildmanifest.Plugin) bool { return p.Name == webCarrier }) {
		for _, p := range plugins {
			if !p.Web || p.Name == webCarrier {
				continue
			}
			if err := webEntry(root, p, &source, &body); err != nil {
				return nil, err
			}
		}
	}
	fmt.Fprintf(&source, "\nconst registry = createFeatureRegistry()\n%sexport const featurePlugins = registry.features()\n", body.String())
	return []byte(source.String()), nil
}

func webEntry(root string, p buildmanifest.Plugin, source, body *strings.Builder) error {
	base := "plugins/" + p.Name + "/web/"
	if err := checkWebFile(root, base+"plugin.ts"); err != nil {
		return err
	}
	alias := "feature_" + strings.ReplaceAll(p.Name, "-", "_")
	fmt.Fprintf(source, "import %s from '../../../%splugin'\n", alias, base)
	args := []string{alias}
	for _, part := range p.Parts {
		path := base + "parts/" + part
		if err := checkWebFile(root, path+".ts"); err != nil {
			return err
		}
		// Neither name can contain a double hyphen. Reserve the doubled
		// separator for the owner/part boundary and a separate import prefix.
		sub := "part_" + strings.ReplaceAll(p.Name+"--"+part, "-", "_")
		fmt.Fprintf(source, "import { sources as %s } from '../../../%s'\n", sub, path)
		args = append(args, "..."+sub)
	}
	fmt.Fprintf(body, "registry.add('%s', %s)\n", p.Name, strings.Join(args, ", "))
	return nil
}

func checkWebFile(root, path string) error {
	info, err := os.Stat(filepath.Join(root, path))
	if err != nil {
		return fmt.Errorf("missing browser entry %s: %w", path, err)
	}
	if !info.Mode().IsRegular() {
		return fmt.Errorf("%s is not a browser entry file", path)
	}
	return nil
}
