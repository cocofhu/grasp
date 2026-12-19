package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestCodingToolDescriptionsMatchBackends(t *testing.T) {
	// The generator checks both directions, ignoring the unset sentinel.
	const root = "../../.."
	if _, err := readTools(root); err != nil {
		t.Fatal(err)
	}
	if err := run(root, "", true); err != nil {
		t.Fatal(err)
	}
}

func TestCheckOutputReportsMissingOrChangedData(t *testing.T) {
	path := filepath.Join(t.TempDir(), "projection")
	if err := checkOutput(path, []byte("correct")); err == nil {
		t.Fatal("missing projection passed the drift check")
	}
	if err := os.WriteFile(path, []byte("correct"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := checkOutput(path, []byte("correct")); err != nil {
		t.Fatal(err)
	}
	if err := checkOutput(path, []byte("changed")); err == nil || !strings.Contains(err.Error(), "out of date") {
		t.Fatalf("drift check error = %v", err)
	}
	if current, err := os.ReadFile(path); err != nil || string(current) != "correct" {
		t.Fatalf("drift check wrote the file: %q, %v", current, err)
	}
}

func TestSelectedToolsChangeAdvertisingAndPreserveSecretFiltering(t *testing.T) {
	const root = "../../.."
	tools, err := readTools(root)
	if err != nil {
		t.Fatal(err)
	}
	active, err := selectTools(tools, []string{"codex", "cursor"})
	if err != nil {
		t.Fatal(err)
	}
	all, err := render(tools, tools)
	if err != nil {
		t.Fatal(err)
	}
	selected, err := render(tools, active)
	if err != nil {
		t.Fatal(err)
	}
	var fullWeb, selectedWeb webOutput
	if err := json.Unmarshal(all[len(all)-1].data, &fullWeb); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(selected[len(selected)-1].data, &selectedWeb); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(selectedWeb.BackendOrder, []string{"cursor", "codex"}) {
		t.Fatalf("backend order = %v", selectedWeb.BackendOrder)
	}
	if !slices.Equal(selectedWeb.SecretEnvKeys, fullWeb.SecretEnvKeys) {
		t.Fatalf("tool selection changed secret filtering: %v", selectedWeb.SecretEnvKeys)
	}
	if !strings.Contains(string(selected[0].data), "ToolID: clicatalog.BackendCodex") || strings.Contains(string(selected[0].data), "ToolID: clicatalog.BackendTrae") {
		t.Fatalf("capabilities do not match selection:\n%s", selected[0].data)
	}
	if _, err := selectTools(tools, []string{"missing"}); err == nil {
		t.Fatal("selection accepted an unknown coding tool")
	}
}
