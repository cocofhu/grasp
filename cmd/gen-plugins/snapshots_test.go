package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSelectedSnapshots(t *testing.T) {
	for _, profile := range []string{"full", "minimal"} {
		out := t.TempDir()
		if err := writeSnapshots("../..", "profiles/"+profile+".yaml", out); err != nil {
			t.Fatal(err)
		}
		for _, file := range []string{"sqlite.golden", "mysql.golden", "postgres.golden"} {
			source, err := os.ReadFile(filepath.Join("../../plugins/storage/database/testdata/schema", file))
			if err != nil {
				t.Fatal(err)
			}
			got, err := os.ReadFile(filepath.Join(out, file))
			if err != nil {
				t.Fatal(err)
			}
			if profile == "full" && !bytes.Equal(source, got) {
				t.Fatalf("full %s changed", file)
			}
			for _, block := range strings.Split(strings.TrimSuffix(string(source), "\n"), "\n\n") {
				header, _, _ := strings.Cut(block, "\n")
				optional := strings.HasPrefix(header, `table "embed_`) || strings.HasPrefix(header, `table "artifact`) || strings.HasPrefix(header, `table "workspace_change_`)
				if bytes.Contains(got, []byte(block)) != (profile == "full" || !optional) {
					t.Errorf("unexpected %s block for %s in %s", header, profile, file)
				}
			}
		}
	}
}

func TestSnapshotRejectsInvalidSelection(t *testing.T) {
	const one = "table \"a\"\n"
	for _, tc := range []struct {
		data  string
		names []string
	}{
		{"broken", []string{"a"}}, {one, []string{"missing"}}, {one, []string{"a", "a"}}, {one + "\n" + one, []string{"a"}},
	} {
		if _, err := selectSnapshot(tc.data, tc.names); err == nil {
			t.Fatalf("accepted %+v", tc)
		}
	}
}
