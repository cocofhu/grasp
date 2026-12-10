package engine

import (
	"context"
	"time"

	"github.com/cocofhu/grasp/internal/lang"
	"github.com/cocofhu/grasp/internal/models"
	"github.com/cocofhu/grasp/internal/nodereg"
	nodeapi "github.com/cocofhu/grasp/internal/nodereg/api"
	"github.com/cocofhu/grasp/internal/prompts"
	"github.com/cocofhu/grasp/internal/runtime"

	"github.com/rs/zerolog/log"
)

// nodeOutcome is the result of executing a single state.
type nodeOutcome struct {
	status   models.NodeRunStatus // completed | failed | cancelled | paused
	outputMd string
	outputs  map[string]any
	events   []models.AcpEvent
	// usage is this save's token delta (added onto StateRun.Usage). nil skips.
	usage *models.TokenUsage
	// usageByModel is this save's per-model delta (added onto StateRun.UsageByModel).
	usageByModel models.TokenUsageByModel
	// execution is the automatic run's CLI route, saved onto the StateRun.
	execution *models.ChatExecution
	err       string
	// handle is the outlet the outcome leaves through, matched against
	// Edge.SourceHandle: a branch case id / "else", a human_gate action id,
	// or pass / fail for verdict Agents. "" is the plain outlet.
	handle string
	// sandboxSetup marks a react node's sandbox/ACP infrastructure failure
	// (distinct from a normal clarify pause or agent execution fault).
	sandboxSetup bool
	// retryable marks a failure the engine may auto-retry from the failure
	// position (see isAutoRetryable / tryAutoRetry). Zero value false means
	// not auto-retryable; only failure construction sites that opt in set true.
	// Display text (err/outputMd) is intentionally decoupled from retryability.
	retryable bool
	// takeover marks the paused outcome of a user-interrupted auto visit.
	takeover bool
	// clarifyReplyToResume is the unanswered human message already present
	// when the visit opened. New submissions are handled by the live queue.
	clarifyReplyToResume *models.ReactMessage
	// result is an Agent execution result finishNode still has to drain
	// node_complete into and judge. nil: the outcome is already judged.
	result *runtime.NodeResult
	// verdict marks a failure the node concluded itself (node_complete
	// status=failed), as opposed to a failed check.
	verdict bool
}

// executeNode dispatches to the per-type executor via the node registry.
func (e *Engine) executeNode(c *execCtx, node *models.Node) nodeOutcome {
	start := time.Now()
	defer func() {
		log.Info().Str("run_id", c.run.ID).Str("node_id", node.ID).
			Str("node_type", string(node.Type)).Int("cost_ms", int(time.Since(start).Milliseconds())).
			Msg("node executed")
	}()

	if err := e.checkAgentProfile(c, node); err != nil {
		msg := prompts.Message(c.graph.LanguageOf(node), err)
		return nodeOutcome{status: models.NodeRunStatusFailed, err: msg, outputMd: msg}
	}

	provider, ok := nodereg.Lookup(node.Type)
	if !ok {
		return execFailed(c, node, prompts.NodeUnknownType, prompts.Args{"Type": node.Type})
	}
	if provider.Execute == nil {
		return execFailed(c, node, prompts.NodeNoExecutor, prompts.Args{"Type": node.Type})
	}
	return e.executeRegisteredNode(context.Background(), c, node, provider)
}

func (e *Engine) executeRegisteredNode(ctx context.Context, c *execCtx, node *models.Node, provider nodeapi.Provider) nodeOutcome {
	var outcome nodeOutcome
	var gateIteration int
	provider.Execute(ctx, nodeapi.Visit{
		Language: func(context.Context) lang.Tag { return c.graph.LanguageOf(node) },
		Config:   node.Config,
		Vars:     c.vars,
		Complete: func(_ context.Context, result nodeapi.Result) {
			status := models.NodeRunStatusCompleted
			if result.Paused {
				status = models.NodeRunStatusPaused
			}
			outcome = nodeOutcome{status: status, outputMd: result.Markdown, outputs: result.Outputs, handle: result.Outlet}
		},
		Evaluate: func(_ context.Context, expr string) (any, error) {
			return evalExpr(expr, e.evalContext(c, nil))
		},
		Assign: func(_ context.Context, name string, value any) {
			c.setVar(name, value)
			e.persistVar(c.run.ID, name, value)
		},
		Guards: func(context.Context) func(string) bool {
			eval := e.evalContext(c, nil)
			return func(expr string) bool { return guardPasses(expr, eval) }
		},
		OutputCard: func(_ context.Context, index int, template string) (map[string]any, bool) {
			return e.buildOutputCard(c, index, template)
		},
		Gate: nodeapi.GateVisit{
			Lookup: func(context.Context) (bool, error) {
				gateIteration = c.iter[node.ID]
				return e.lookupGateVisit(c, node, gateIteration)
			},
			Create: func(context.Context) { e.createGateVisit(c, node, gateIteration) },
		},
		Agent: e.agentNodeVisit(c, node, &outcome),
	})
	return outcome
}

// execFailed is the outcome of a node that could not run at all.
func execFailed(c *execCtx, node *models.Node, reason prompts.Key, args prompts.Args) nodeOutcome {
	l := c.graph.LanguageOf(node)
	msg := prompts.Text(l, reason, args)
	return nodeOutcome{status: models.NodeRunStatusFailed, err: msg, outputMd: prompts.Text(l, prompts.NodeExecFailed, prompts.Args{"Error": msg})}
}
