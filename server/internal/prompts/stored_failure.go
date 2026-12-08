package prompts

import (
	"unicode/utf8"

	"github.com/cocofhu/grasp/internal/lang"
)

// Text the platform stores on a Solo session or a sandbox renders in the
// language of the Agent it serves.

// maxFailureText bounds a failure stored on a record.
const maxFailureText = 500

// StoredFailureText renders err for a record stored in language l.
func StoredFailureText(l lang.Tag, err error) string {
	if err == nil {
		return ""
	}
	s := Message(l, err)
	if len(s) <= maxFailureText {
		return s
	}
	n := maxFailureText
	for n > 0 && !utf8.RuneStart(s[n]) {
		n--
	}
	return s[:n]
}
