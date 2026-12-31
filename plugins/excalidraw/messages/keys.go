// Package messages owns localized descriptions of the diagram tool.
package messages

import (
	"embed"

	"github.com/cocofhu/grasp/kernel/i18n"
)

//go:embed locales
var files embed.FS

var catalog = i18n.MustLoad(files)
var Save = catalog.Key("tool_spec.save_excalidraw")
