// Package messages owns the projects plugin translations.
package messages

import (
	"embed"

	"github.com/cocofhu/grasp/kernel/i18n"
)

//go:embed locales
var files embed.FS

var catalog = i18n.MustLoad(files)

var (
	ToolSpecWorkspaceCreate = catalog.Key("tool_spec.workspace_create")
)
