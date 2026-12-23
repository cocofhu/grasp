package messages

import "github.com/cocofhu/grasp/kernel/i18n"

// StoredFailureText honors the byte limit of this plugin's persisted failures.
func StoredFailureText(l i18n.Tag, err error) string {
	return i18n.BoundedMessage(l, err, 500)
}
