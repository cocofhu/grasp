package noderegtest

import (
	"context"
	"errors"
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
	models.NodeTypeInput:     {api.ExecInput, input},
	models.NodeTypeOutput:    {api.ExecOutput, output},
	models.NodeTypeSetVar:    {api.ExecSetVar, setVar},
	models.NodeTypeBranch:    {api.ExecBranch, branch},
	models.NodeTypeAgent:     {api.ExecAgent, agent},
	models.NodeTypeHumanGate: {api.ExecHumanGate, humanGate},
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

func setVar(t *testing.T, provider api.Provider) {
	var calls []string
	vars := map[string]any{"seed": 6}
	result := run(t, provider, api.Visit{
		Vars: vars,
		Config: map[string]any{"assignments": []any{
			"malformed assignment",
			map[string]any{"var": "", "expr": "ignored"},
			map[string]any{"var": "first", "expr": "seed"},
			map[string]any{"var": "second", "expr": "first"},
			map[string]any{"var": "fallback", "expr": "invalid expression"},
		}},
		Evaluate: func(_ context.Context, expr string) (any, error) {
			calls = append(calls, "eval/"+expr)
			if value, ok := vars[expr].(int); ok {
				return value + 1, nil
			}
			return nil, errors.New("invalid expression")
		},
		Assign: func(_ context.Context, name string, value any) {
			calls = append(calls, "assign/"+name)
			vars[name] = value
		},
	})
	wantCalls := []string{"eval/seed", "assign/first", "eval/first", "assign/second", "eval/invalid expression", "assign/fallback"}
	if !slices.Equal(calls, wantCalls) {
		t.Fatalf("variable operations = %v, want %v", calls, wantCalls)
	}
	want := map[string]any{"vars": map[string]any{"seed": 6, "first": 7, "second": 8, "fallback": "invalid expression"}}
	if result.Paused || !reflect.DeepEqual(result.Outputs, want) {
		t.Fatalf("variable result = %#v, want %#v", result, want)
	}
}

func branch(t *testing.T, provider api.Provider) {
	const matchingGuard = "pass"
	var calls []string
	result := run(t, provider, api.Visit{
		Config: map[string]any{"cases": []any{
			"skip",
			map[string]any{"id": " ", "when": matchingGuard},
			map[string]any{"id": "no", "when": "fail"},
			map[string]any{"id": " hit ", "when": matchingGuard},
			map[string]any{"id": "later", "when": matchingGuard},
		}},
		Guards: func(context.Context) func(string) bool {
			calls = append(calls, "context")
			return func(expr string) bool {
				calls = append(calls, expr)
				return expr == matchingGuard
			}
		},
	})
	if want := []string{"context", "fail", "pass"}; !slices.Equal(calls, want) {
		t.Fatalf("branch checks = %v, want %v", calls, want)
	}
	want := api.Result{Markdown: "Matched branch #4 (hit)", Outputs: map[string]any{"matched": "hit"}, Outlet: "hit"}
	if !reflect.DeepEqual(result, want) {
		t.Fatalf("branch result = %#v, want %#v", result, want)
	}
}

func humanGate(t *testing.T, provider api.Provider) {
	for _, tc := range []struct {
		name     string
		resolved bool
		err      error
		created  int
		paused   bool
	}{
		{name: "resolved", resolved: true},
		{name: "waiting", paused: true},
		{name: "lookup failed", err: errors.New("row unavailable"), created: 1, paused: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			reads, creates := 0, 0
			result := run(t, provider, api.Visit{Gate: api.GateVisit{
				Lookup: func(context.Context) (bool, error) {
					reads++
					return tc.resolved, tc.err
				},
				Create: func(context.Context) { creates++ },
			}})
			if reads != 1 || creates != tc.created || result.Paused != tc.paused {
				t.Fatalf("gate result = %#v, reads %d, creates %d", result, reads, creates)
			}
			if tc.resolved && result.Outputs["resolved"] != true {
				t.Fatalf("missing resolved output: %#v", result)
			}
		})
	}
}

func agent(t *testing.T, provider api.Provider) {
	for _, tc := range []struct {
		name                           string
		caps, clarify, pending, review bool
		passed                         bool
		want                           []string
	}{
		{name: "missing caps", want: []string{"caps", "missing"}},
		{name: "clarify", caps: true, clarify: true, want: []string{"caps", "clarify", "open"}},
		{name: "already complete", caps: true, want: []string{"caps", "clarify", "run"}},
		{name: "no review", caps: true, pending: true, want: []string{"caps", "clarify", "run", "reviews"}},
		{name: "cannot enter review", caps: true, pending: true, review: true, want: []string{"caps", "clarify", "run", "reviews", "judge"}},
		{name: "enter review", caps: true, pending: true, review: true, passed: true, want: []string{"caps", "clarify", "run", "reviews", "judge", "enter"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var calls []string
			mark := func(name string) func(context.Context) {
				return func(context.Context) { calls = append(calls, name) }
			}
			check := func(name string, value bool) func(context.Context) bool {
				return func(ctx context.Context) bool {
					mark(name)(ctx)
					return value
				}
			}
			provider.Execute(context.Background(), api.Visit{Agent: api.AgentVisit{
				HasCapabilities: check("caps", tc.caps),
				Missing:         mark("missing"),
				IsClarify:       check("clarify", tc.clarify),
				OpenClarify:     mark("open"),
				RunAutomatic:    check("run", tc.pending),
				ReviewEnabled:   check("reviews", tc.review),
				JudgeForReview:  check("judge", tc.passed),
				EnterReview:     mark("enter"),
			}})
			if !slices.Equal(calls, tc.want) {
				t.Fatalf("Agent operations = %v, want %v", calls, tc.want)
			}
		})
	}
}
