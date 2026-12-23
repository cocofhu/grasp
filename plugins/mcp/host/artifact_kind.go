package mcp

import (
	"strings"

	"github.com/cocofhu/grasp/kernel/i18n"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/attachments"
	mcpmsg "github.com/cocofhu/grasp/plugins/mcp/messages"
)

// InferWriteArtifactKind picks a kind using the artifact contract.
func InferWriteArtifactKind(name string) string {
	return attachments.InferWriteArtifactKind(name)
}

// ResolveWriteArtifactKind infers text formats and rejects binary uploads.
func ResolveWriteArtifactKind(name, kind string) (string, error) {
	name = strings.TrimSpace(name)
	kind = strings.ToLower(strings.TrimSpace(kind))

	if kind == "" {
		kind = InferWriteArtifactKind(name)
	}
	if kind == string(attachments.ArtifactKindImage) {
		return "", i18n.NewError(mcpmsg.McpArtifactKindImageForbidden, i18n.Args{"Name": name})
	}
	return kind, nil
}

// ValidateImageArtifactUpload checks the name before importing bytes.
func ValidateImageArtifactUpload(name string) error {
	name = strings.TrimSpace(name)
	if name == "" {
		return i18n.NewError(mcpmsg.McpArtifactNameEmpty, nil)
	}
	return nil
}
