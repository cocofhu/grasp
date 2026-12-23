// Package messages owns the projects plugin translations.
package messages

import (
	"embed"

	"github.com/cocofhu/grasp/internal/prompts"
)

//go:embed locales
var files embed.FS

var catalog = prompts.MustLoad(files)

var (
	ToolSpecWorkspaceCreate = catalog.Key("tool_spec.workspace_create")
)
