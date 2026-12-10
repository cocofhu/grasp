package apperr

import (
	"net/http"
	"testing"
)

func TestVisitEndedErrorKeepsConflictStatus(t *testing.T) {
	for _, message := range []string{"visit has ended", "shared review visit ended"} {
		err := NewVisitEnded(message)
		if err.Status != http.StatusConflict || err.Code != VisitEnded || err.Error() != message {
			t.Fatalf("unexpected visit error: %#v", err)
		}
	}
}
