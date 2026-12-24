package main

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

func TestOptionDescriptorsCoverRuntimeEnvironment(t *testing.T) {
	root := filepath.Join("..", "..")
	options, err := options(root)
	if err != nil {
		t.Fatal(err)
	}
	known := map[string]bool{}
	for _, option := range options {
		known[option.Env] = true
	}
	files, err := filepath.Glob(filepath.Join(root, "plugins", "*", "settings", "*.go"))
	if err != nil || len(files) == 0 {
		t.Fatalf("plugin settings: %v, %v", files, err)
	}
	// Include string keys in the S3 destination map as well as direct env calls.
	re := regexp.MustCompile(`(?:env(?:\.Int)?\("([A-Z0-9_]+)"\)|"(GRASP_[A-Z0-9_]+)":)`)
	for _, file := range append(files, filepath.Join(root, "cmd", "grasp", "config", "config.go")) {
		if strings.HasSuffix(file, "_test.go") {
			continue
		}
		data, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		for _, match := range re.FindAllStringSubmatch(string(data), -1) {
			key := match[1] + match[2]
			if !known[key] {
				t.Errorf("%s: runtime environment %s has no option descriptor", file, key)
			}
		}
	}
}

func TestRejectsInvalidPluginDescriptors(t *testing.T) {
	root := t.TempDir()
	host := filepath.Join(root, "cmd", "grasp", "config")
	plugin := filepath.Join(root, "plugins", "demo", "settings")
	for _, dir := range []string{host, plugin} {
		if err := os.MkdirAll(dir, 0700); err != nil {
			t.Fatal(err)
		}
	}
	write := func(dir, src string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, "options.json"), []byte(src), 0600); err != nil {
			t.Fatal(err)
		}
	}
	const example = `[{"env":"GRASP_KEY","yaml":"server.key","type":"string","en":"Key","zh":"键"}]`
	write(host, example)
	valid := strings.ReplaceAll(example, "GRASP_KEY", "GRASP_OTHER")
	for _, bad := range []string{example, "null", "[]", valid + valid, strings.Replace(valid, "GRASP_OTHER", "OTHER", 1), strings.Replace(valid, "string", "typo", 1), strings.Replace(valid, "zh", "z_h", 1)} {
		write(plugin, bad)
		if _, err := options(root); err == nil {
			t.Errorf("accepted invalid descriptor %s", bad)
		}
	}
	write(plugin, valid)
	values, err := options(root)
	if err != nil || len(values) != 2 || values[1].Env != "GRASP_OTHER" {
		t.Fatalf("options: %#v %v", values, err)
	}
}
