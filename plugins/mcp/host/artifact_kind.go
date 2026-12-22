package mcp

import (
	"strings"

	artifactapi "github.com/cocofhu/grasp/internal/conversationwire/artifact/api"
	"github.com/cocofhu/grasp/internal/models"
	"github.com/cocofhu/grasp/internal/prompts"
)

// InferWriteArtifactKind picks a kind using the artifact contract.
func InferWriteArtifactKind(name string) string {
	return artifactapi.InferWriteArtifactKind(name)
}

// ResolveWriteArtifactKind infers text formats and rejects binary uploads.
func ResolveWriteArtifactKind(name, kind string) (string, error) {
	name = strings.TrimSpace(name)
	kind = strings.ToLower(strings.TrimSpace(kind))

	if kind == "" {
		kind = InferWriteArtifactKind(name)
	}
	if kind == string(models.ArtifactKindImage) {
		return "", prompts.NewError(prompts.McpArtifactKindImageForbidden, prompts.Args{"Name": name})
	}
	return kind, nil
}

// ValidateImageArtifactUpload checks the name before importing bytes.
func ValidateImageArtifactUpload(name string) error {
	name = strings.TrimSpace(name)
	if name == "" {
		return prompts.NewError(prompts.McpArtifactNameEmpty, nil)
	}
	return nil
}
