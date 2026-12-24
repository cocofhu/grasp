package main

import (
	"net/url"
	"os"
	"path/filepath"
	"testing"

	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/text"
)

// Check the repository before pruning. A selected README can link to another
// plugin's guide even if the two plugins are not shipped together.
func TestPluginReadmes(t *testing.T) {
	manifests, err := filepath.Glob("../../plugins/*/plugin.yaml")
	if err != nil || len(manifests) == 0 {
		t.Fatalf("plugin manifests: %v", err)
	}
	for _, manifest := range manifests {
		file := filepath.Join(filepath.Dir(manifest), "README.md")
		data, err := os.ReadFile(file)
		if err != nil {
			t.Error(err)
			continue
		}
		linkedEntry := false
		doc := goldmark.DefaultParser().Parse(text.NewReader(data))
		err = ast.Walk(doc, func(node ast.Node, entering bool) (ast.WalkStatus, error) {
			if !entering {
				return ast.WalkContinue, nil
			}
			var dest []byte
			switch n := node.(type) {
			case *ast.Link:
				dest = n.Destination
				if filepath.Clean(string(dest)) == "plugin.go" {
					linkedEntry = true
				}
			case *ast.Image:
				dest = n.Destination
			default:
				return ast.WalkContinue, nil
			}
			link, err := url.Parse(string(dest))
			if err != nil {
				return ast.WalkStop, err
			}
			if !link.IsAbs() && link.Host == "" && link.Path != "" && !filepath.IsAbs(link.Path) {
				if _, err := os.Stat(filepath.Join(filepath.Dir(file), link.Path)); err != nil {
					return ast.WalkStop, err
				}
			}
			return ast.WalkContinue, nil
		})
		if !linkedEntry {
			t.Errorf("%s must link to its plugin.go", file)
		}
		if err != nil {
			t.Errorf("%s: %v", file, err)
		}
	}
}
