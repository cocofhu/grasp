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
	Outlet   string
	Paused   bool
}

// Visit gives an executor the node inputs and the operations for the current
// engine visit. The callbacks use the original run and node state.
type Visit struct {
	Language   func(context.Context) lang.Tag
	Config     map[string]any
	Vars       map[string]any
	Complete   func(context.Context, Result)
	Evaluate   func(context.Context, string) (any, error)
	Assign     func(context.Context, string, any)
	Guards     func(context.Context) func(string) bool
	OutputCard func(context.Context, int, string) (map[string]any, bool)
	Gate       GateVisit
	Agent      AgentVisit
}

type GateVisit struct {
	Lookup func(context.Context) (resolved bool, err error)
	Create func(context.Context)
}

type AgentVisit struct {
	HasCapabilities func(context.Context) bool
	Missing         func(context.Context)
	IsClarify       func(context.Context) bool
	OpenClarify     func(context.Context)
	RunAutomatic    func(context.Context) bool
	ReviewEnabled   func(context.Context) bool
	JudgeForReview  func(context.Context) bool
	EnterReview     func(context.Context)
}
