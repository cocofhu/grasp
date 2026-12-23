package attachments

import "strings"

// InferWriteArtifactKind picks a text (or image) kind from the file extension.
// Unknown / missing extensions default to markdown to preserve the historical
// empty-kind behavior for freeform names.
func InferWriteArtifactKind(name string) string {
	n := strings.ToLower(strings.TrimSpace(name))
	switch {
	case strings.HasSuffix(n, ".json"):
		return "json"
	case strings.HasSuffix(n, ".yaml"), strings.HasSuffix(n, ".yml"):
		return "yaml"
	case strings.HasSuffix(n, ".html"), strings.HasSuffix(n, ".htm"):
		return "html"
	case strings.HasSuffix(n, ".md"), strings.HasSuffix(n, ".markdown"):
		return "markdown"
	case strings.HasSuffix(n, ".txt"):
		return "text"
	case strings.HasSuffix(n, ".png"),
		strings.HasSuffix(n, ".jpg"),
		strings.HasSuffix(n, ".jpeg"),
		strings.HasSuffix(n, ".webp"),
		strings.HasSuffix(n, ".gif"):
		return "image"
	default:
		return "markdown"
	}
}
