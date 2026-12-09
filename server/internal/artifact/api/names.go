package api

import "strings"

// reservedArtifactExpectedKind maps platform contract / reserved artifact names
// to the only kind write_artifact may store for them.
var reservedArtifactExpectedKind = map[string]string{
	"page.html":                  "html",
	"plan.json":                  "json",
	"clarified_requirement.json": "json",
	"research.json":              "json",
	"root_cause.json":            "json",
	"test_result.json":           "json",
	"review.json":                "json",
	"implementation_result.json": "json",
	"merge_request.json":         "json",
	"preflight.json":             "json",
	"node_complete.json":         "json",
}

// ExpectedKindForReservedName returns the expected kind for a platform
// reserved/contract artifact name, or false when name is not reserved.
func ExpectedKindForReservedName(name string) (string, bool) {
	name = strings.TrimSpace(name)
	if name == "" {
		return "", false
	}
	if kind, ok := reservedArtifactExpectedKind[name]; ok {
		return kind, true
	}
	return "", false
}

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
