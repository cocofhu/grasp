package main

import (
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/cocofhu/grasp/internal/buildmanifest"
)

func TestOptionalPluginCombinations(t *testing.T) {
	const missingProvider = "cmd/gen-plugins/testdata/missing-artifact-provider.yaml"
	root := generatorFixture(t, buildmanifest.Default, missingProvider)
	full, err := buildmanifest.Read(root, buildmanifest.Default)
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"redis", "ssh-gateway", "artifact", "reference", "workspace-changes", "desktop-browser", "page-harness", "web"} {
		t.Run("without-"+name, func(t *testing.T) {
			selected := full
			selected.Plugins = withoutName(t, full.Plugins, name)
			selected.Parts = maps.Clone(full.Parts)
			switch name {
			case "artifact":
				selected.Parts["reference"] = withoutName(t, full.Parts["reference"], "artifact")
			case "reference":
				delete(selected.Parts, "reference")
			}
			checkOptionalProduct(t, root, selected)
		})
	}
	t.Run("github-only", func(t *testing.T) {
		selected := full
		selected.Parts = map[string][]string{"reference": {"github"}}
		checkOptionalProduct(t, root, selected)
	})
	t.Run("missing-artifact-provider", func(t *testing.T) {
		err := run(root, missingProvider, false)
		if err == nil || !strings.Contains(err.Error(), "plugins/reference/parts/artifact.Inputs.Artifacts") ||
			!strings.Contains(err.Error(), "missing provider") || !strings.Contains(err.Error(), "ReferenceAccess") {
			t.Fatalf("wanted a missing Artifact reference provider, got %v", err)
		}
	})
}

func checkOptionalProduct(t *testing.T, root string, selected buildmanifest.Selection) {
	t.Helper()
	manifest := writeSelection(t, root, selected)
	if err := run(root, manifest, false); err != nil {
		t.Fatal(err)
	}
	profile, api := reproducibleProduct(t, root, manifest)
	// The generator orders plugins by dependency, but preserves part order.
	got := slices.Sorted(slices.Values(profile.Plugins))
	want := slices.Sorted(slices.Values(selected.Plugins))
	parts := maps.Clone(selected.Parts)
	if slices.Contains(want, "page-harness") && slices.Contains(want, "web") {
		parts["page-harness"] = []string{"embed"}
	}
	if !slices.Equal(got, want) || !maps.EqualFunc(profile.Parts, parts, slices.Equal[[]string]) {
		t.Fatalf("want plugins %v and parts %v, got %v and %v", want, parts, got, profile.Parts)
	}
	checkOwnedRoutes(t, profile, api)
	checkReferenceContract(t, selected.Parts["reference"], profile, api)
	checkOptionalBindings(t, root, profile)
}

func checkOptionalBindings(t *testing.T, root string, profile product) {
	t.Helper()
	read := func(path string) string {
		t.Helper()
		data, err := os.ReadFile(filepath.Join(root, path))
		if err != nil {
			t.Fatal(err)
		}
		return string(data)
	}
	services := read("cmd/grasp/services_gen.go")
	redis := slices.Contains(profile.Plugins, "redis")
	if strings.Contains(services, "pluginRedis.Register") != redis || strings.Contains(services, "out.Redis.Wakeups") != redis {
		t.Errorf("expected Redis registration and wakeups present=%t", redis)
	}

	tests := read("internal/plugintest/registry_gen.go")
	if strings.Contains(services, "out.Redis.Deltas") != redis || strings.Contains(tests, "pluginRedis.New(") != redis {
		t.Errorf("expected matching Redis delta bindings in server and test assembly, selected=%t", redis)
	}

	mounts := read("plugins/http/router/mounts_gen.go")
	tools := read("plugins/mcp/host/tools_gen.go")
	for _, name := range []string{"artifact", "reference", "workspace-changes", "ssh-gateway", "desktop-browser", "page-harness", "web"} {
		owner, err := buildmanifest.ReadPlugin(root, name)
		if err != nil {
			t.Fatal(err)
		}
		want := slices.Contains(profile.Plugins, name)
		if strings.Contains(mounts, `groups("`+name+`")`) != want {
			t.Errorf("expected %s route mount present=%t", name, want)
		}
		for _, tool := range owner.Tools {
			if slices.Contains(profile.Tools, tool.Name) != want || strings.Contains(tools, `"`+tool.Name+`"`) != want {
				t.Errorf("expected %s tool %s present=%t in profile and MCP registry", name, tool.Name, want)
			}
		}
	}

	server := read("cmd/grasp/plugins_gen.go")
	if strings.Count(services, "pluginUsage.Register") != 1 || strings.Count(server, "out.Usage.Reporter") != 2 {
		t.Error("expected a single usage service shared by Sandbox and Agent Loop")
	}
	browser := read("web/src/plugins/registry.generated.ts")
	web := slices.Contains(profile.Plugins, "web")
	checkSSHBindings(t, profile, server, browser, web)
	desktop := slices.Contains(profile.Plugins, "desktop-browser")
	if strings.Contains(server, "feature_desktop_browser.Register") != desktop ||
		strings.Contains(browser, "plugins/desktop-browser/web/plugin'") != (web && desktop) {
		t.Errorf("expected desktop registration on server=%t, web=%t", desktop, web && desktop)
	}
	for _, source := range []string{"conversation", "github", "artifact"} {
		want := slices.Contains(profile.Parts["reference"], source)
		if strings.Contains(server, "plugins/reference/parts/"+source+`"`) != want ||
			strings.Contains(browser, "plugins/reference/web/parts/"+source+"'") != (web && want) {
			t.Errorf("reference/%s: expected server=%t, browser=%t", source, want, web && want)
		}
	}
}

func checkSSHBindings(t *testing.T, profile product, server, browser string, web bool) {
	t.Helper()
	gateway := slices.Contains(profile.Plugins, "ssh-gateway")
	if strings.Contains(server, "feature_ssh_gateway.Register") != gateway ||
		strings.Contains(server, "plugins/ssh-gateway") != gateway {
		t.Errorf("expected SSH listener registration and import present=%t", gateway)
	}
	if strings.Contains(browser, "plugins/ssh-gateway/web/plugin'") != (web && gateway) {
		t.Errorf("expected SSH Web contributions present=%t", web && gateway)
	}
}
