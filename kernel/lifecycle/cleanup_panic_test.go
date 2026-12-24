package lifecycle

import (
	"context"
	"slices"
	"strings"
	"testing"
)

func TestCleanupPanic(t *testing.T) {
	var actions []string
	makeStep := func(name string) Step {
		return Step{Name: name, Start: func(context.Context) (Stop, error) {
			return func(context.Context) error {
				actions = append(actions, name)
				if name == "B" {
					panic("cleanup B")
				}
				return nil
			}, nil
		}}
	}
	stop, err := Start(t.Context(), makeStep("A"), makeStep("B"), makeStep("C"))
	if err != nil {
		t.Fatal(err)
	}
	first := stop(t.Context())
	if first == nil || !strings.Contains(first.Error(), "cleanup B") || stop(t.Context()) != first {
		t.Fatalf("cleanup error was not retained: %v", first)
	}
	if !slices.Equal(actions, []string{"C", "B", "A"}) {
		t.Fatal("earlier acquisition skipped on release panic")
	}
}
