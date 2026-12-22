// Command gen-codingtools projects the repository's coding tool descriptions.
package main

import (
	"bytes"
	"errors"
	"flag"
	"fmt"
	"os"
	"path/filepath"

	"github.com/cocofhu/grasp/internal/buildmanifest"
)

func main() {
	check := flag.Bool("check", false, "fail if any generated file is missing or differs")
	root := flag.String("root", ".", "repository root")
	manifest := flag.String("manifest", os.Getenv("GRASP_PLUGINS"), "selection in the repository (default profiles/full.yaml)")
	flag.Parse()
	if err := run(*root, *manifest, *check); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run(root, manifest string, check bool) error {
	selection, err := buildmanifest.Read(root, manifest)
	if err != nil {
		return err
	}
	tools, err := readTools(root)
	if err != nil {
		return err
	}
	active, err := selectTools(tools, selection.CodingTools)
	if err != nil {
		return err
	}
	outputs, err := render(tools, active)
	if err != nil {
		return err
	}
	efforts, err := os.ReadFile(filepath.Join(root, "plugins/agent/modelconfig/api/toolpolicy/provider_efforts.json"))
	if err != nil {
		return err
	}
	outputs = append(outputs, output{"web/src/data/provider-efforts.generated.json", efforts})
	var failures []error
	for _, output := range outputs {
		path := filepath.Join(root, output.path)
		if check {
			failures = append(failures, checkOutput(path, output.data))
			continue
		}
		if err := os.WriteFile(path, output.data, 0o644); err != nil {
			failures = append(failures, err)
		}
	}
	return errors.Join(failures...)
}

func selectTools(tools []tool, names []string) ([]tool, error) {
	if names == nil {
		return tools, nil
	}
	selected := make(map[string]bool, len(names))
	for _, name := range names {
		selected[name] = true
	}
	active := make([]tool, 0, len(names))
	for _, item := range tools {
		if selected[item.ID] {
			active = append(active, item)
			delete(selected, item.ID)
		}
	}
	for _, name := range names {
		if selected[name] {
			return nil, fmt.Errorf("unknown coding tool %q in build manifest", name)
		}
	}
	return active, nil
}

func checkOutput(path string, expected []byte) error {
	actual, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	if !bytes.Equal(actual, expected) {
		return fmt.Errorf("%s is out of date. Run go run ./cmd/gen-codingtools from the repository root", path)
	}
	return nil
}
