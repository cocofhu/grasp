package main

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/cocofhu/grasp/internal/buildmanifest"
)

// Build from reviewed snapshots, never from live models. The server still
// compares every registered model with the embedded contract on startup.
func writeSnapshots(root, manifest, dir string) error {
	selection, err := buildmanifest.Read(root, manifest)
	if err != nil {
		return err
	}
	plugins, err := selection.LoadPlugins(root)
	if err != nil {
		return err
	}
	tables := []string{"grasp_bootstrap"}
	for _, p := range plugins {
		tables = append(tables, p.Tables...)
	}
	source := filepath.Join(root, "plugins/storage/database/testdata/schema")
	info, err := os.Stat(source)
	if err != nil {
		return err
	}
	if dest, err := os.Stat(dir); err == nil && os.SameFile(info, dest) {
		return fmt.Errorf("schema output cannot replace the repository snapshots")
	}
	for _, driver := range []string{"sqlite", "mysql", "postgres"} {
		file := driver + ".golden"
		data, err := os.ReadFile(filepath.Join(source, file))
		if err != nil {
			return err
		}
		subset, err := selectSnapshot(string(data), tables)
		if err != nil {
			return fmt.Errorf("%s: %w", file, err)
		}
		if err := writeRegistry(filepath.Join(dir, file), []byte(subset), false); err != nil {
			return err
		}
	}
	return nil
}

// Copy whole table blocks verbatim, including indexes and constraints.
func selectSnapshot(data string, tables []string) (string, error) {
	blocks := map[string]string{}
	for block := range strings.SplitSeq(strings.TrimSuffix(data, "\n"), "\n\n") {
		header, _, _ := strings.Cut(block, "\n")
		table, err := strconv.Unquote(strings.TrimPrefix(header, "table "))
		if err != nil || table == "" || blocks[table] != "" || !strings.HasPrefix(header, "table ") {
			return "", fmt.Errorf("invalid or duplicate schema header %q", header)
		}
		blocks[table] = block
	}
	var selected []string
	for _, table := range tables {
		block, ok := blocks[table]
		if !ok {
			return "", fmt.Errorf("missing or duplicate table %q", table)
		}
		selected = append(selected, block)
		delete(blocks, table)
	}
	slices.Sort(selected)
	return strings.Join(selected, "\n\n") + "\n", nil
}
