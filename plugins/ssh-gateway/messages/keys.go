// Package messages owns the SSH gateway's client-facing messages.
package messages

import (
	"embed"

	"github.com/cocofhu/grasp/kernel/i18n"
)

//go:embed locales
var files embed.FS

var catalog = i18n.MustLoad(files)

var (
	DialFailed  = catalog.Key("ssh.dial_failed")
	GatewayFull = catalog.Key("ssh.gateway_full")
	SandboxFull = catalog.Key("ssh.sandbox_full")
)
