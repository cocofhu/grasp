package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestCodingToolDescriptionsMatchBackends(t *testing.T) {
	// The generator checks both directions, ignoring the unset sentinel.
	const root = "../../.."
	if _, err := readTools(root); err != nil {
		t.Fatal(err)
	}
	if err := run(root, true); err != nil {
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
