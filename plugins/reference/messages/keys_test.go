package messages

import (
	"strings"
	"testing"

	"github.com/cocofhu/grasp/kernel/i18n"
)

func TestSessionEntrySingular(t *testing.T) {
	if got := i18n.Text(i18n.EN, ReferenceSessionEntry, i18n.Args{"ID": "r", "Title": "t", "Messages": 1}); !strings.HasSuffix(got, "(1 message") {
		t.Fatalf("singular = %q", got)
	}
}
