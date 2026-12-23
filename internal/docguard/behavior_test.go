package docguard

import (
	"strings"
	"testing"
	"testing/fstest"

	"github.com/cocofhu/grasp/internal/buildmanifest"
)

func TestDocumentationFilesFollowManifest(t *testing.T) {
	repo := fstest.MapFS{
		"cmd/fixture.go":                                  {},
		"architecture.json":                               {Data: []byte(`{"seams":{"extension":{"definition":"internal/book/api"}},"modules":{"book":{"dir":"internal/book"}}}`)},
		"plugins/foo/architecture.json":                   {Data: []byte(`{"modules":{"foo":{"dir":"."}}}`)},
		"plugins/foo/MODULE.md":                           {},
		"sandbox-gateway/gateway/internal/driver/SEAM.md": {},
		"internal/fixtures/testdata/invalid/SEAM.md":      {},
	}
	a, err := buildmanifest.ReadArchitecture(repo)
	if err != nil {
		t.Fatal(err)
	}
	files, err := documentationFiles(repo, a)
	if err != nil {
		t.Fatal(err)
	}
	if len(files) != 4 {
		t.Fatalf("expected two module files and two seam files, got %v", files)
	}
	for _, filename := range []string{
		"internal/book/MODULE.md", "plugins/foo/MODULE.md",
		"internal/book/api/SEAM.md", "sandbox-gateway/gateway/internal/driver/SEAM.md",
	} {
		if _, ok := files[filename]; !ok {
			t.Errorf("missing document %s", filename)
		}
	}
}

func TestModuleDocumentationRendersManifestBlocks(t *testing.T) {
	const filename = "internal/book/MODULE.md"
	repo := fstest.MapFS{
		"internal/book/api/view.go":     {},
		"internal/notes with spaces.md": {},
	}
	before := sampleModuleDoc + "\n"
	module := &moduleEntry{Tables: []string{"Zebra", "Ant"}, Deps: []string{"zeta", "alpha"}}
	got, err := checkDocument(repo, filename, []byte(before), module)
	if err != nil {
		t.Fatal(err)
	}
	want := strings.Replace(before, "Old ownership.", "- `Ant`\n- `Zebra`", 1)
	want = strings.Replace(want, "Old dependencies.", "- `alpha`\n- `zeta`", 1)
	if string(got) != want {
		t.Fatalf("generated documentation differs\ngot:\n%s\nwant:\n%s", got, want)
	}
	again, err := checkDocument(repo, filename, got, module)
	if err != nil || string(again) != want {
		t.Fatalf("generation must be deterministic: %v\n%s", err, again)
	}
}

func TestModuleDocumentationRejectsInvalidContent(t *testing.T) {
	const filename = "internal/book/MODULE.md"
	repo := fstest.MapFS{
		"internal/book/api/view.go":     {},
		"internal/notes with spaces.md": {},
	}
	for _, test := range []struct {
		name   string
		before string
		after  string
		error  string
	}{
		{name: "missing heading", before: "## Context", after: "## Other", error: "## Context"},
		{name: "fenced heading is not a section", before: "## Context", after: "```\n## Context\n```", error: "## Context"},
		{name: "duplicate heading", before: "## Context", after: "## Context\n\n## Context", error: "found 2"},
		{name: "Han character", before: "Text.", after: "Text. \u4e2d", error: "use English"},
		{name: "broken reference link", before: "api/view.go#api", after: "api/old.go", error: "api/old.go"},
		{name: "broken inline link", before: "<../notes%20with%20spaces.md>", after: "no.md", error: "no.md"},
		{name: "broken raw HTML link", before: "Text.", after: "<a href=\"absent.md\">view</a>", error: "absent.md"},
		{name: "wrong block position", before: "\n<!-- BEGIN GENERATED: owned tables -->", after: "\nA paragraph.\n<!-- BEGIN GENERATED: owned tables -->", error: "directly after"},
		{name: "unclosed block", before: "<!-- END GENERATED: owned tables -->", after: "", error: "complete generated block"},
		{name: "block overlaps a heading", before: "Old ownership.", after: "Old ownership.\n## Another heading", error: "close the generated block"},
	} {
		t.Run(test.name, func(t *testing.T) {
			source := strings.Replace(sampleModuleDoc, test.before, test.after, 1)
			_, err := checkDocument(repo, filename, []byte(source), &moduleEntry{})
			if err == nil || !strings.Contains(err.Error(), test.error) {
				t.Fatalf("expected %q error, got %v", test.error, err)
			}
		})
	}
}

const sampleModuleDoc = `# Book

## Context

Text.

## Responsibilities

Text.

## Owned tables

<!-- BEGIN GENERATED: owned tables -->
Old ownership.
<!-- END GENERATED: owned tables -->

Registration information is maintained here.

## Public API

Use the [view][api] and [notes](<../notes%20with%20spaces.md>). [External](https://example.com/docs).

[api]: api/view.go#api

## Allowed dependencies

<!-- BEGIN GENERATED: allowed dependencies -->
Old dependencies.
<!-- END GENERATED: allowed dependencies -->

## Invariants

Text.

## In-process state

Text.

## Tests

Text.
`

func TestModuleDocIsUniqueAndLocal(t *testing.T) {
	for _, dir := range []string{"", "../outside", "/tmp", ".", "cmd/grasp"} {
		a := buildmanifest.Architecture{Seams: map[string]buildmanifest.Seam{}, Modules: map[string]buildmanifest.Module{
			"app": {Dir: "cmd/grasp"}, "peer": {Dir: dir},
		}}
		if _, err := documentationFiles(fstest.MapFS{}, a); err == nil || !strings.Contains(err.Error(), "MODULE.md") {
			t.Errorf("invalid module directory %q: %v", dir, err)
		}
	}
}
