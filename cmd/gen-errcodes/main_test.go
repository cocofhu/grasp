package main

import (
	"encoding/json"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"
)

func TestErrorCodeManifestIsCurrent(t *testing.T) {
	if err := generate("../..", "../../web/src/data/errorCodes.generated.json", true); err != nil {
		t.Fatal(err)
	}
}

func examples(other string) fstest.MapFS {
	return fstest.MapFS{
		"kernel/errors/errors.yaml":          {Data: []byte("ResourceNotFound: {code: resource_not_found, kind: NotFound, id: NotFound}")},
		"plugins/example-plugin/errors.yaml": {Data: []byte("SomeError: {code: some_error, kind: NotFound}")},
		"plugins/example-plugin/plugin.go":   {Data: []byte("package example")},
		"plugins/other/errors.yaml":          {Data: []byte(other)},
		"plugins/other/plugin.go":            {Data: []byte("package other")},
	}
}

func TestPluginErrorsRejectConflicts(t *testing.T) {
	for _, entry := range []string{
		"OtherError: {code: some_error, kind: NotFound}",
		"OtherError: {code: resource_not_found, kind: NotFound}",
		"notExported: {code: other, kind: NotFound}",
		"Valid: {code: Bad.Value, kind: NotFound}",
		"Valid: {code: other, kind: InvalidKind}",
		"Valid: {code: other, kind: NotFound, id: Other}",
		"Valid: {code: other, kind: NotFound, extra: true}",
		"Valid: {code: other}",
		"Valid: other",
		"Some: {code: one, kind: NotFound}\nSome: {code: two, kind: NotFound}",
		"{}",
	} {
		if _, err := declarations(examples(entry)); err == nil {
			t.Errorf("accepted %q", entry)
		}
	}
}

func TestErrorsAreNamespacedAndRemovedWithOwner(t *testing.T) {
	repo := examples("SomeError: {kind: NotFound}")
	root := t.TempDir()
	for name, data := range repo {
		if err := write(filepath.Join(root, name), data.Data, false); err != nil {
			t.Fatal(err)
		}
	}
	out := filepath.Join(root, "web/errorCodes.generated.json")
	if err := generate(root, out, false); err != nil {
		t.Fatal(err)
	}
	if err := generate(root, out, true); err != nil {
		t.Fatal(err)
	}
	read := func(name string) string {
		t.Helper()
		data, err := os.ReadFile(filepath.Join(root, name))
		if err != nil {
			t.Fatal(err)
		}
		return string(data)
	}
	kernel := read("kernel/errors/codes_gen.go")
	if !strings.Contains(kernel, "Kernel.NotFound") || strings.Contains(kernel, "some_error") || strings.Contains(kernel, "plugins/") {
		t.Fatalf("wrong kernel declarations: %s", kernel)
	}
	var ids map[string]string
	if err := json.Unmarshal([]byte(read("web/errorIds.generated.json")), &ids); err != nil {
		t.Fatal(err)
	}
	if len(ids) != 3 || ids["resource_not_found"] != "Kernel.NotFound" || ids["some_error"] != "ExamplePlugin.SomeError" || ids["Other.SomeError"] != "Other.SomeError" {
		t.Fatalf("wrong IDs: %v", ids)
	}
	if got := read("plugins/example-plugin/errors_gen.go"); !strings.Contains(got, "package example") || !strings.Contains(got, "plugins/example-plugin/api/errcodes") {
		t.Fatal(got)
	}
	if got := read("plugins/example-plugin/api/errcodes/codes_gen.go"); !strings.Contains(got, "{SomeError, \"ExamplePlugin.SomeError\", apperr.KindNotFound}") || !strings.Contains(got, "apperr.MustRegister(d.code, d.id, d.kind)") {
		t.Fatal(got)
	}
	if got := read("plugins/other/api/errcodes/codes_gen.go"); !strings.Contains(got, `SomeError apperr.Code = "Other.SomeError"`) {
		t.Fatal(got)
	}
	if err := os.Remove(filepath.Join(root, "plugins/other/errors.yaml")); err != nil {
		t.Fatal(err)
	}
	if err := generate(root, out, true); err == nil {
		t.Fatal("obsolete code was accepted")
	}
	if err := generate(root, out, false); err != nil {
		t.Fatal(err)
	}
	for _, file := range []string{"plugins/other/errors_gen.go", "plugins/other/api/errcodes/codes_gen.go"} {
		if _, err := fs.Stat(os.DirFS(root), file); !os.IsNotExist(err) {
			t.Fatalf("%s still exists: %v", file, err)
		}
	}
	if strings.Contains(read("web/errorIds.generated.json"), "Other.SomeError") {
		t.Fatal("deleted plugin remained in the browser manifest")
	}
}

func TestCatalogRejectsTrailingDocuments(t *testing.T) {
	const file = "kernel/errors/errors.yaml"
	for _, extra := range []string{"", "Second: {kind: InternalError}", "First: {kind: InternalError}", "Invalid: ["} {
		repo := fstest.MapFS{file: {Data: []byte("First: {kind: InternalError}\n---\n" + extra + "\n")}}
		if _, err := readCatalog(repo, file); err == nil || !strings.Contains(err.Error(), file) {
			t.Fatalf("unexpected result for second document %q: %v", extra, err)
		}
	}
}
