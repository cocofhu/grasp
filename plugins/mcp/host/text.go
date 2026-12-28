package mcp

import (
	"github.com/cocofhu/grasp/kernel/i18n"
	mcpmsg "github.com/cocofhu/grasp/plugins/mcp/messages"
)

func trunc(s string, max int) string {
	r := []rune(s)
	if len(r) <= max {
		return s
	}
	return string(r[:max]) + i18n.Text(i18n.EN, mcpmsg.McpTruncated, i18n.Args{"Runes": len(r)})
}
