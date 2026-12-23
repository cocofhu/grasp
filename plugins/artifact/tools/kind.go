package tools

import (
	"strings"

	"github.com/cocofhu/grasp/kernel/i18n"
	toolregistry "github.com/cocofhu/grasp/plugins/mcp/api"
	mcpmsg "github.com/cocofhu/grasp/plugins/mcp/messages"
)

// Infer the text format and reserve images for the upload channel.
func resolveWriteArtifactKind(name, kind string) (string, error) {
	name = strings.TrimSpace(name)
	kind = strings.ToLower(strings.TrimSpace(kind))

	if kind == "" {
		kind = toolregistry.InferWriteArtifactKind(name)
	}
	const imageKind = "image"
	if kind == imageKind {
		return "", i18n.NewError(mcpmsg.McpArtifactKindImageForbidden, i18n.Args{"Name": name})
	}
	return kind, nil
}
