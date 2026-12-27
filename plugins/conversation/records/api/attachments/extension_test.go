package attachments

import "testing"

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
		if got := InferWriteArtifactKind(tc.name); got != tc.want {
			t.Fatalf("%q: got %q want %q", tc.name, got, tc.want)
		}
	}
}
