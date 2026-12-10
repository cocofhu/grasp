package uppercase_test

import (
	"testing"

	"example.com/formatseam/internal/formatter/api"
	"example.com/formatseam/internal/formatter/formattest"
	"example.com/formatseam/internal/formatter/uppercase"
)

func TestProviderContract(t *testing.T) {
	formattest.RunContractTests(t, func() api.Provider {
		return uppercase.Provider{}
	})
	if got := (uppercase.Provider{}).Format(t.Context(), "Grasp"); got != "GRASP" {
		t.Errorf("Format = %q, want GRASP", got)
	}
}
