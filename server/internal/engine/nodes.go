package engine

import (
	"fmt"
	"strings"
	"time"

	"github.com/cocofhu/grasp/internal/models"
	"github.com/cocofhu/grasp/internal/nodereg"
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

	spec, ok := nodereg.Get(node.Type)
	if !ok {
		return execFailed(c, node, prompts.NodeUnknownType, prompts.Args{"Type": node.Type})
	}
	switch spec.Exec {
	case nodereg.ExecInput:
		return e.execInput(c, node)
	case nodereg.ExecOutput:
		return e.execOutput(c, node)
	case nodereg.ExecSetVar:
		return e.execSetVar(c, node)
	case nodereg.ExecBranch:
		return e.execBranch(c, node)
	case nodereg.ExecAgent:
		return e.execAgent(c, node)
	case nodereg.ExecHumanGate:
		return e.execGate(c, node)
	default:
		return execFailed(c, node, prompts.NodeNoExecutor, prompts.Args{"Type": node.Type})
	}
}

// execFailed is the outcome of a node that could not run at all.
func execFailed(c *execCtx, node *models.Node, reason prompts.Key, args prompts.Args) nodeOutcome {
	l := c.graph.LanguageOf(node)
	msg := prompts.Text(l, reason, args)
	return nodeOutcome{status: models.NodeRunStatusFailed, err: msg, outputMd: prompts.Text(l, prompts.NodeExecFailed, prompts.Args{"Error": msg})}
}

func (e *Engine) execInput(c *execCtx, node *models.Node) nodeOutcome {
	out := map[string]any{"validated": true}
	for k, v := range c.vars {
		out[k] = v
	}
	return nodeOutcome{status: models.NodeRunStatusCompleted, outputMd: prompts.Text(c.graph.LanguageOf(node), prompts.NodeInputValidated, nil), outputs: out}
}

func (e *Engine) execSetVar(c *execCtx, node *models.Node) nodeOutcome {
	assignments, _ := node.Config["assignments"].([]any)
	for _, a := range assignments {
		m, ok := a.(map[string]any)
		if !ok {
			continue
		}
		name, _ := m["var"].(string)
		expr, _ := m["expr"].(string)
		if name == "" {
			continue
		}
		v, err := evalExpr(expr, e.evalContext(c, nil))
		if err != nil {
			v = expr
		}
		c.setVar(name, v)
		e.persistVar(c.run.ID, name, v)
	}
	snap := map[string]any{}
	for k, v := range c.vars {
		snap[k] = v
	}
	return nodeOutcome{status: models.NodeRunStatusCompleted, outputMd: prompts.Text(c.graph.LanguageOf(node), prompts.NodeVarsAssigned, prompts.Args{"Vars": fmt.Sprint(snap)}), outputs: map[string]any{"vars": snap}}
}

// branchElse is the handle a branch leaves through when no case matches.
const branchElse = "else"

// execBranch picks the first case whose when-guard passes and leaves through
// the edge whose sourceHandle is that case's id ("else" when none match).
func (e *Engine) execBranch(c *execCtx, node *models.Node) nodeOutcome {
	cases, _ := node.Config["cases"].([]any)
	ec := e.evalContext(c, nil)
	for i, ci := range cases {
		m, ok := ci.(map[string]any)
		if !ok {
			continue
		}
		id := strings.TrimSpace(str(m["id"]))
		when, _ := m["when"].(string)
		if id != "" && guardPasses(when, ec) {
			return nodeOutcome{status: models.NodeRunStatusCompleted,
				outputMd: prompts.Text(c.graph.LanguageOf(node), prompts.NodeBranchMatched, prompts.Args{"N": i + 1, "Case": id}),
				outputs:  map[string]any{"matched": id}, handle: id}
		}
	}
	return nodeOutcome{status: models.NodeRunStatusCompleted, outputMd: prompts.Text(c.graph.LanguageOf(node), prompts.NodeBranchElse, nil),
		outputs: map[string]any{"matched": branchElse}, handle: branchElse}
}
