package messages

import (
	"strings"
	"testing"

	"github.com/cocofhu/grasp/internal/lang"
	"github.com/cocofhu/grasp/internal/prompts"
)

func TestSessionEntrySingular(t *testing.T) {
	if got := prompts.Text(lang.EN, ReferenceSessionEntry, prompts.Args{"ID": "r", "Title": "t", "Messages": 1}); !strings.HasSuffix(got, "(1 message") {
		t.Fatalf("singular = %q", got)
	}
}
