package api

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

// Historical feedback-ledger file names. Lists, search, and reads treat these
// as absent. The names stay recognizable so leftover rows are not shown.
const (
	FeedbackIndexArtifactName = "feedback_index.json"
	FeedbackArtifactPrefix    = "feedback."
)

// IsFeedbackArtifactName reports whether name is a historical feedback-ledger file.
func IsFeedbackArtifactName(name string) bool {
	name = strings.TrimSpace(name)
	return name == FeedbackIndexArtifactName || strings.HasPrefix(name, FeedbackArtifactPrefix)
}
