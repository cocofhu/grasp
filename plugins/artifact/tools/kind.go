package tools

import (
	"strings"

	"github.com/cocofhu/grasp/kernel/i18n"
	artifactmsg "github.com/cocofhu/grasp/plugins/artifact/messages"
	toolregistry "github.com/cocofhu/grasp/plugins/mcp/api"
)

// Infer the text format and reserve images for the upload channel.
func resolveWriteArtifactKind(name, kind string) (string, error) {
	kind = strings.ToLower(strings.TrimSpace(kind))

	if kind == "" {
		kind = toolregistry.InferWriteArtifactKind(name)
	}
	const imageKind = "image"
	if kind == imageKind {
		return "", i18n.NewError(artifactmsg.McpArtifactKindImageForbidden, i18n.Args{"Name": name})
	}
	return kind, nil
}
