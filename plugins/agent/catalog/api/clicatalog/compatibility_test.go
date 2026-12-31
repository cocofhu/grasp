package clicatalog

import (
	"errors"
	"strings"
	"testing"
)

func TestOrderedCompatibility(t *testing.T) {
	stop := errors.New("stop")
	appendStep := func(text string, err error) func(*strings.Builder) error {
		return func(b *strings.Builder) error {
			b.WriteString(text)
			return err
		}
	}
	chain := CompatibilityChain[*strings.Builder]{
		{Apply: appendStep("a", nil)},
		{Backend: BackendCodex, Apply: appendStep("b", nil)},
		{Backend: BackendClaudeCode, Apply: appendStep("c", stop)},
		{Apply: appendStep("d", nil)},
	}
	var result strings.Builder
	if err := chain.Run(&result); err != nil || result.String() != "ad" {
		t.Fatal(result.String(), err)
	}
	result.Reset()
	if err := chain.Run(&result, BackendCodex, BackendCodex); err != nil || result.String() != "abd" {
		t.Fatal(result.String(), err)
	}
	result.Reset()
	if err := chain.Run(&result, BackendClaudeCode); !errors.Is(err, stop) || result.String() != "ac" {
		t.Fatal(result.String(), err)
	}
}
