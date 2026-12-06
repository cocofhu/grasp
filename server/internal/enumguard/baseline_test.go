package enumguard

import (
	"errors"
	"go/token"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const (
	firstDecl  = "internal/example.go#first"
	secondDecl = "internal/example.go#second"
)

func testFinding(key string) finding {
	return finding{
		pos: token.Position{Line: 17, Column: 3}, path: "internal/example.go",
		decl: key, message: "bare literal",
	}
}

func TestLiteralBaselineDrift(t *testing.T) {
	for _, tt := range []struct {
		name   string
		stored map[string]int
		hits   []finding
		want   string
	}{
		{"new", map[string]int{}, []finding{testFinding(firstDecl)}, "internal/example.go:17:3: bare literal"},
		{"excess", map[string]int{firstDecl: 1}, []finding{testFinding(firstDecl), testFinding(firstDecl)}, "internal/example.go:17:3: bare literal"},
		{"decrease", map[string]int{firstDecl: 2}, []finding{testFinding(firstDecl)}, "is 2 but only 1 remain"},
		{"resolved", map[string]int{firstDecl: 1}, nil, "is 1 but only 0 remain"},
		{"zero entry", map[string]int{firstDecl: 0}, nil, "is 0 but only 0 remain"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), literalBaseline)
			if err := writeBaseline(path, tt.stored, true); err != nil {
				t.Fatal(err)
			}
			err := reconcileBaseline(path, tt.hits, false, false)
			if err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Errorf("reconcileBaseline error = %v, want %q", err, tt.want)
			}
		})
	}
}

func TestLiteralBaselineInit(t *testing.T) {
	path := filepath.Join(t.TempDir(), literalBaseline)
	hits := []finding{testFinding(secondDecl), testFinding(firstDecl)}
	if err := reconcileBaseline(path, hits, true, false); err != nil {
		t.Fatal(err)
	}
	if err := reconcileBaseline(path, nil, true, false); !errors.Is(err, os.ErrExist) {
		t.Fatalf("reinitializing baseline = %v, want file exists", err)
	}
	want := "{\n  \"internal/example.go#first\": 1,\n  \"internal/example.go#second\": 1\n}\n"
	if got := readBaselineFile(t, path); got != want {
		t.Errorf("baseline = %q, want %q", got, want)
	}
}

func TestLiteralBaselineShrink(t *testing.T) {
	path := filepath.Join(t.TempDir(), literalBaseline)
	if err := writeBaseline(path, map[string]int{firstDecl: 2, secondDecl: 1}, true); err != nil {
		t.Fatal(err)
	}
	before := readBaselineFile(t, path)
	for _, hits := range [][]finding{
		{testFinding("internal/example.go#new")},
		{testFinding(secondDecl), testFinding(secondDecl)},
	} {
		if err := reconcileBaseline(path, hits, false, true); err == nil ||
			!strings.Contains(err.Error(), "internal/example.go:17:3") {
			t.Errorf("expanding baseline = %v, want an error with the location", err)
		}
		if got := readBaselineFile(t, path); got != before {
			t.Fatalf("an expansion changed the baseline to %q", got)
		}
	}
	hits := []finding{testFinding(firstDecl)}
	if err := reconcileBaseline(path, hits, false, true); err != nil {
		t.Fatal(err)
	}
	if got, want := readBaselineFile(t, path), "{\n  \"internal/example.go#first\": 1\n}\n"; got != want {
		t.Errorf("baseline = %q, want %q", got, want)
	}
	if err := reconcileBaseline(path, hits, false, false); err != nil {
		t.Fatal(err)
	}
}

func readBaselineFile(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}
