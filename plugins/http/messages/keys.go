// Package messages owns the http plugin translations.
package messages

import (
	"embed"

	"github.com/cocofhu/grasp/kernel/i18n"
)

//go:embed locales
var files embed.FS

var catalog = i18n.MustLoad(files)

var (
	PageProxyUnreachableBody    = catalog.Key("page.proxy_unreachable_body")
	PageProxyUnreachableHeading = catalog.Key("page.proxy_unreachable_heading")
	PageProxyUnreachableTitle   = catalog.Key("page.proxy_unreachable_title")
)
