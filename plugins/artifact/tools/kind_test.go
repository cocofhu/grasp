package tools

import (
	"strings"
	"testing"

	toolregistry "github.com/cocofhu/grasp/plugins/mcp/api"
)

func TestInferWriteArtifactKind(t *testing.T) {
	cases := []struct {
		name string
		want string
	}{
		{"a.json", "json"},
		{"a.YAML", "yaml"},
		{"b.yml", "yaml"},
		{"page.html", "html"},
		{"x.HTM", "html"},
		{"note.md", "markdown"},
		{"README.markdown", "markdown"},
		{"plain.txt", "text"},
		{"shot.png", "image"},
		{"photo.JPG", "image"},
		{"noext", "markdown"},
	}
	for _, tc := range cases {
		if got := toolregistry.InferWriteArtifactKind(tc.name); got != tc.want {
			t.Fatalf("%q: got %q want %q", tc.name, got, tc.want)
		}
	}
}

func TestResolveWriteArtifactKind(t *testing.T) {
	cases := []struct {
		name    string
		kind    string
		want    string
		wantErr string
	}{
		// Infer omitted kinds from extensions.
		{"page.html", "", "html", ""},
		{"note.md", "", "markdown", ""},
		{"cfg.yaml", "", "yaml", ""},
		{"freeform", "", "markdown", ""},

		{"page.html", "markdown", "markdown", ""},
		// Only the upload channel accepts image bytes.
		{"shot-1.png", "image", "", "artifact-upload"},
		{"note.md", "image", "", "artifact-upload"},
		{"shot-1.png", "", "", "artifact-upload"}, // empty infers image then reject

		{"page.html", "html", "html", ""},
		{"note.md", "markdown", "markdown", ""},
		{"foo.txt", "html", "html", ""},
	}
	for _, tc := range cases {
		got, err := resolveWriteArtifactKind(tc.name, tc.kind)
		if tc.wantErr != "" {
			if err == nil {
				t.Fatalf("%s kind=%q: want error containing %q, got nil", tc.name, tc.kind, tc.wantErr)
			}
			if !strings.Contains(err.Error(), tc.wantErr) {
				t.Fatalf("%s kind=%q: error %q missing %q", tc.name, tc.kind, err.Error(), tc.wantErr)
			}
			continue
		}
		if err != nil {
			t.Fatalf("%s kind=%q: unexpected err %v", tc.name, tc.kind, err)
		}
		if got != tc.want {
			t.Fatalf("%s kind=%q: got %q want %q", tc.name, tc.kind, got, tc.want)
		}
	}
}

func TestValidateImageArtifactUpload(t *testing.T) {
	const pngHeader = "iVBORw0KGgo="
	if err := validateImage("shot.png", pngHeader); err != nil {
		t.Fatalf("shot.png: %v", err)
	}
	if err := validateImage("", pngHeader); err == nil {
		t.Fatal("empty name should fail")
	}
}
