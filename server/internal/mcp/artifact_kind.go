package mcp

import (
	"strings"

	artifactapi "github.com/cocofhu/grasp/internal/artifact/api"
	"github.com/cocofhu/grasp/internal/models"
	"github.com/cocofhu/grasp/internal/prompts"
)

// ExpectedKindForReservedName returns the artifact contract's required kind.
func ExpectedKindForReservedName(name string) (string, bool) {
	return artifactapi.ExpectedKindForReservedName(name)
}

// InferWriteArtifactKind picks a kind using the artifact contract.
func InferWriteArtifactKind(name string) string {
	return artifactapi.InferWriteArtifactKind(name)
}

// ResolveWriteArtifactKind normalizes kind for write_artifact before Save:
// empty kind is inferred (reserved name first, else extension); kind=image is
// always rejected; an explicit kind that disagrees with a reserved name fails.
func ResolveWriteArtifactKind(name, kind string) (string, error) {
	name = strings.TrimSpace(name)
	kind = strings.ToLower(strings.TrimSpace(kind))

	if kind == "" {
		if exp, ok := ExpectedKindForReservedName(name); ok {
			kind = exp
		} else {
			kind = InferWriteArtifactKind(name)
		}
	}

	if kind == string(models.ArtifactKindImage) {
		if exp, ok := ExpectedKindForReservedName(name); ok {
			return "", prompts.NewError(prompts.McpArtifactKindImageReserved, prompts.Args{"Name": name, "Expected": exp})
		}
		return "", prompts.NewError(prompts.McpArtifactKindImageForbidden, prompts.Args{"Name": name})
	}

	if exp, ok := ExpectedKindForReservedName(name); ok && kind != exp {
		return "", prompts.NewError(prompts.McpArtifactKindMismatch, prompts.Args{"Name": name, "Expected": exp, "Kind": kind})
	}

	return kind, nil
}

// ValidateImageArtifactUpload rejects names that must never be stored as
// kind=image via the CLI-only upload channel (reserved contract names).
func ValidateImageArtifactUpload(name string) error {
	name = strings.TrimSpace(name)
	if name == "" {
		return prompts.NewError(prompts.McpArtifactNameEmpty, nil)
	}
	if exp, ok := ExpectedKindForReservedName(name); ok {
		return prompts.NewError(prompts.McpScreenshotReservedName, prompts.Args{"Name": name, "Expected": exp})
	}
	return nil
}
