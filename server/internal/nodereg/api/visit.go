package api

import (
	"context"

	"github.com/cocofhu/grasp/internal/lang"
)

// Result describes the ordinary output of a node visit. The engine retains
// ownership of persistence and of the Agent's execution-specific result.
type Result struct {
	Markdown string
	Outputs  map[string]any
}

// Visit gives an executor the node inputs and the operations for the current
// engine visit. The callbacks use the original run and node state.
type Visit struct {
	Language   func(context.Context) lang.Tag
	Config     map[string]any
	Vars       map[string]any
	Complete   func(context.Context, Result)
	OutputCard func(context.Context, int, string) (map[string]any, bool)
	Agent      func(context.Context)
}
