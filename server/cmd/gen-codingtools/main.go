// Command gen-codingtools projects the repository's coding tool descriptions.
package main

import (
	"bytes"
	"errors"
	"flag"
	"fmt"
	"os"
	"path/filepath"
)

func main() {
	check := flag.Bool("check", false, "fail if any generated file is missing or differs")
	root := flag.String("root", "..", "repository root (default for server/)")
	flag.Parse()
	if err := run(*root, *check); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run(root string, check bool) error {
	tools, err := readTools(root)
	if err != nil {
		return err
	}
	outputs, err := render(tools)
	if err != nil {
		return err
	}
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

func checkOutput(path string, expected []byte) error {
	actual, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	if !bytes.Equal(actual, expected) {
		return fmt.Errorf("%s is out of date. Run go run ./cmd/gen-codingtools from server/", path)
	}
	return nil
}
