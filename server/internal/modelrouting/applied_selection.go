package modelrouting

import "strings"

// AppliedOrInitialModelID returns the model recorded on the live chat or its opening value on older rows.
func AppliedOrInitialModelID(applied bool, appliedID, initialID string) string {
	if applied {
		return strings.TrimSpace(appliedID)
	}
	return strings.TrimSpace(initialID)
}
