package formattest

import (
	"testing"

	"example.com/formatseam/internal/formatter/api"
)

func RunContractTests(t *testing.T, newProvider func() api.Provider) {
	t.Helper()
	provider := newProvider()
	if provider == nil {
		t.Fatal("formatter provider is nil")
	}
	ctx := t.Context()
	if got := provider.Format(ctx, ""); got != "" {
		t.Errorf("empty input returned %q", got)
	}
	const input = "Grasp example"
	first := provider.Format(ctx, input)
	if first == "" {
		t.Fatal("nonempty input returned an empty result")
	}
	if second := provider.Format(ctx, input); second != first {
		t.Errorf("same input returned %q then %q", first, second)
	}
}
