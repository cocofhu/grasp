package engine

import "github.com/cocofhu/grasp/internal/engine/internal/expression"

type EvalContext = expression.EvalContext

func evalExpr(s string, ctx EvalContext) (any, error) { return expression.Eval(s, ctx) }

func guardPasses(s string, ctx EvalContext) bool { return expression.GuardPasses(s, ctx) }
