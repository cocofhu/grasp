package noderegtest

import (
	"context"
	"fmt"
	"reflect"
	"slices"
	"testing"

	"github.com/cocofhu/grasp/internal/lang"
	"github.com/cocofhu/grasp/internal/models"
	"github.com/cocofhu/grasp/internal/nodereg/api"
)

type contract struct {
	kind api.ExecKind
	test func(*testing.T, api.Provider)
}

var contracts = map[api.Name]contract{
	models.NodeTypeInput:  {api.ExecInput, input},
	models.NodeTypeOutput: {api.ExecOutput, output},
	models.NodeTypeAgent:  {api.ExecAgent, agent},
}

// RunContractTests exercises the existing execution behavior of each node type.
func RunContractTests(t *testing.T, newProvider func() api.Provider) {
	t.Helper()
	provider := newProvider()
	expected, ok := contracts[provider.Spec.Type]
	if !ok {
		t.Fatalf("missing node contract for %q", provider.Spec.Type)
	}
	if provider.Execute == nil || provider.Spec.Exec != expected.kind {
		t.Fatalf("unexpected executor for %q: %v", provider.Spec.Type, provider.Spec.Exec)
	}
	expected.test(t, provider)
}

func run(t *testing.T, provider api.Provider, visit api.Visit) api.Result {
	t.Helper()
	var result api.Result
	completions := 0
	visit.Language = func(context.Context) lang.Tag { return lang.EN }
	visit.Complete = func(_ context.Context, outcome api.Result) {
		result = outcome
		completions++
	}
	provider.Execute(context.Background(), visit)
	if completions != 1 {
		t.Fatalf("node completed %d times", completions)
	}
	return result
}

func input(t *testing.T, provider api.Provider) {
	result := run(t, provider, api.Visit{Vars: map[string]any{"validated": "from input", "score": 7}})
	want := api.Result{Markdown: "Input validated.", Outputs: map[string]any{"validated": "from input", "score": 7}}
	if !reflect.DeepEqual(result, want) {
		t.Fatalf("input result = %#v, want %#v", result, want)
	}
}

func output(t *testing.T, provider api.Provider) {
	const hiddenTemplate = "hidden"
	var calls []string
	result := run(t, provider, api.Visit{
		Config: map[string]any{"results": []any{"first", hiddenTemplate, "last"}},
		OutputCard: func(_ context.Context, index int, template string) (map[string]any, bool) {
			calls = append(calls, fmt.Sprintf("%d/%s", index, template))
			return map[string]any{"source": template}, template != hiddenTemplate
		},
	})
	if want := []string{"1/first", "2/hidden", "2/last"}; !slices.Equal(calls, want) {
		t.Fatalf("output card requests = %v, want %v", calls, want)
	}
	want := api.Result{Markdown: "Workflow complete.", Outputs: map[string]any{
		"outputCards": []map[string]any{{"source": "first"}, {"source": "last"}},
		"results":     []string{"first", "hidden", "last"},
	}}
	if !reflect.DeepEqual(result, want) {
		t.Fatalf("output result = %#v, want %#v", result, want)
	}
}

func agent(t *testing.T, provider api.Provider) {
	calls := 0
	provider.Execute(t.Context(), api.Visit{Agent: func(ctx context.Context) {
		if ctx != t.Context() {
			t.Fatal("missing visit context")
		}
		calls++
	}})
	if calls != 1 {
		t.Fatalf("session visits = %d, want 1", calls)
	}
}
