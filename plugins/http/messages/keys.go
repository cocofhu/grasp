// Package messages owns the http plugin translations.
package messages

import (
	"embed"

	"github.com/cocofhu/grasp/internal/prompts"
)

//go:embed locales
var files embed.FS

var catalog = prompts.MustLoad(files)

var (
	PageProxyUnreachableBody    = catalog.Key("page.proxy_unreachable_body")
	PageProxyUnreachableHeading = catalog.Key("page.proxy_unreachable_heading")
	PageProxyUnreachableTitle   = catalog.Key("page.proxy_unreachable_title")
)
