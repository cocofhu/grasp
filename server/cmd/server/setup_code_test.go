package main

import (
	"bytes"
	"encoding/hex"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/cocofhu/grasp/internal/config"
	"github.com/cocofhu/grasp/internal/database"
)

func TestSetupCodeStdout(t *testing.T) {
	if os.Getenv("GRASP_TEST_SETUP_CODE_COMMAND") == "1" {
		os.Args = []string{"grasp-server", "setup-code"}
		main()
		os.Exit(0)
	}
	dir := t.TempDir()
	path := filepath.Join(dir, "grasp.db")
	db, err := database.Open(config.DatabaseConfig{Driver: "sqlite", Path: path})
	if err != nil {
		t.Fatal(err)
	}
	if err := database.Close(db); err != nil {
		t.Fatal(err)
	}
	t.Setenv("GRASP_TEST_SETUP_CODE_COMMAND", "1")
	t.Setenv("GRASP_DB", path)
	t.Setenv("CONFIG_PATH", filepath.Join(dir, "missing.yaml"))
	t.Setenv("LOG_LEVEL", "info")
	for _, pretty := range []string{"0", "1"} {
		t.Setenv("LOG_PRETTY", pretty)
		cmd := exec.CommandContext(t.Context(), os.Args[0], "-test.run=^TestSetupCodeStdout$")
		cmd.Dir = dir
		var stderr bytes.Buffer
		cmd.Stderr = &stderr
		out, err := cmd.Output()
		if err != nil {
			t.Fatalf("setup-code exited with %v: %s", err, stderr.Bytes())
		}
		code, err := hex.DecodeString(string(bytes.TrimSuffix(out, []byte{'\n'})))
		if err != nil || len(code) != 32 || stderr.Len() == 0 {
			t.Fatalf("expected only an installation code on stdout and diagnostics on stderr (pretty=%s)", pretty)
		}
	}
}
