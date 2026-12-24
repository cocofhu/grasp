package messages

import (
	"strings"

	"github.com/cocofhu/grasp/kernel/i18n"
)

// ReadHelp collects optional tool instructions in source registration order.
type ReadHelp []i18n.Key

func (help ReadHelp) Description(language i18n.Tag) string {
	var out strings.Builder
	out.WriteString(i18n.Text(language, ToolReadReferenceDescription, nil))
	for _, key := range help {
		if language != i18n.ZH {
			out.WriteByte(' ')
		}
		out.WriteString(i18n.Text(language, key, nil))
	}
	return out.String()
}
