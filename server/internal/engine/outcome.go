package engine

import (
	"context"
	"strings"

	"github.com/cocofhu/grasp/internal/lang"
	"github.com/cocofhu/grasp/internal/mcp"
	"github.com/cocofhu/grasp/internal/models"
	"github.com/cocofhu/grasp/internal/prompts"
	"github.com/cocofhu/grasp/internal/runtime"
	"github.com/rs/zerolog/log"
)

// consumeNodeOutcome drains the agent's node_complete mark and merges its
// outputs into res. Missing mark or status=failed yields a failed nodeOutcome.
//
// CAPA A7: when the Host memory mark is missing, adopt a parseable
// node_complete.json when present; otherwise classify failure with the evidence
// triple Host Peek ∪ current-iteration StateRun.McpCalls ∪ artifact state —
// never treat "Host buffer currently empty" alone as "tool surface unreachable".
func (e *Engine) consumeNodeOutcome(c *execCtx, node *models.Node, res *runtime.NodeResult) (nodeOutcome, bool) {
	o, ok := e.host.TakeOutcome(c.run.ID, node.ID)
	if !ok {
		if adopted, adoptedOK := e.adoptOutcomeArtifact(c, node); adoptedOK {
			o = adopted
			ok = true
		}
	}
	l := node.EffectiveLanguage()
	if !ok {
		reason := e.missingOutcomeErr(c, node)
		// True-zero MCP + no artifact usually means the tool surface was
		// unreachable (API/transport blip), not that the agent forgot a call —
		// mark retryable so NodeAutoRetryMax can recover with a fresh attempt.
		retryable := reason == prompts.NodeMcpSurfaceEmpty
		errMsg := prompts.Text(l, reason, nil)
		return nodeOutcome{
			status:   models.NodeRunStatusFailed,
			err:      errMsg,
			outputMd: prompts.Text(l, prompts.NodeFailed, prompts.Args{"Error": errMsg}),
			outputs:  res.Outputs,
			events:   res.Events,
			usage:    res.Usage, usageByModel: res.UsageByModel, execution: res.Execution,
			retryable: retryable,
		}, false
	}
	return applyNodeOutcome(l, res, o)
}

// applyNodeOutcome merges a drained node_complete mark into res. A mark with
// status=failed yields the node's failing verdict, worded in language l.
func applyNodeOutcome(l lang.Tag, res *runtime.NodeResult, o mcp.NodeOutcome) (nodeOutcome, bool) {
	res.Outputs = mcp.MergeOutcomeOutputs(res.Outputs, o)
	if o.Status == mcp.OutcomeFailed {
		errMsg := strings.TrimSpace(o.Error)
		if errMsg == "" {
			errMsg = strings.TrimSpace(o.Summary)
		}
		if errMsg == "" {
			errMsg = "agent reported failure"
		}
		md := prompts.Text(l, prompts.NodeFailed, prompts.Args{"Error": errMsg})
		if strings.TrimSpace(res.OutputMd) != "" {
			md = res.OutputMd + "\n\n---\n**outcome failed**:" + errMsg
		}
		return nodeOutcome{
			status:   models.NodeRunStatusFailed,
			err:      errMsg,
			outputMd: md,
			outputs:  res.Outputs,
			events:   res.Events,
			usage:    res.Usage, usageByModel: res.UsageByModel, execution: res.Execution,
			verdict: true,
		}, false
	}
	return nodeOutcome{}, true
}

// adoptOutcomeArtifact restores a parseable node_complete.json into the Host
// buffer and returns it for immediate consume. success and failed marks both
// count as "normally finalized" (differ only in result).
func (e *Engine) adoptOutcomeArtifact(c *execCtx, node *models.Node) (mcp.NodeOutcome, bool) {
	if e == nil || e.host == nil || c == nil || node == nil {
		return mcp.NodeOutcome{}, false
	}
	o, state := e.host.PeekOutcomeArtifact(c.run.ID)
	if state != mcp.OutcomeArtifactAdoptable {
		return mcp.NodeOutcome{}, false
	}
	e.host.RestoreOutcomeFromArtifact(c.run.ID, node.ID)
	// Restore leaves the mark in the buffer; drain so callers mirror TakeOutcome.
	taken, ok := e.host.TakeOutcome(c.run.ID, node.ID)
	if !ok {
		taken = o
	}
	log.Info().Str("run_id", c.run.ID).Str("node_id", node.ID).
		Str("status", taken.Status).
		Msg("adopted node_complete.json after Host mark missing")
	return taken, true
}

// currentIterationMcpCalls returns StateRun.McpCalls for the node's latest
// (current) iteration row — durable evidence after flushMcpCalls.
func (e *Engine) currentIterationMcpCalls(runID, nodeID string) []models.McpCall {
	if e == nil || e.db == nil || runID == "" || nodeID == "" {
		return nil
	}
	var sr models.StateRun
	if err := e.db.Where("run_id = ? AND node_id = ?", runID, nodeID).
		Order("iteration desc, id desc").First(&sr).Error; err != nil {
		return nil
	}
	return sr.McpCalls
}

// afterDefaultChecks runs the optional business RPC validator only after
// platform DefaultChecks have already passed (artifacts, test/review gates,
// preview ports, etc.). Default failure paths must not call this.
func (e *Engine) afterDefaultChecks(c *execCtx, node *models.Node, oc nodeOutcome) nodeOutcome {
	if oc.status != models.NodeRunStatusCompleted && oc.status != models.NodeRunStatusPaused {
		return oc
	}
	status := mcp.OutcomeSuccess
	if s, _ := oc.outputs["outcome_status"].(string); s == mcp.OutcomeFailed {
		status = mcp.OutcomeFailed
	}
	in := mcp.OutcomeValidateIn{
		RunID:    c.run.ID,
		NodeID:   node.ID,
		NodeType: string(node.Type),
		Language: c.graph.LanguageOf(node),
		Outcome: mcp.NodeOutcome{
			Status:  status,
			Summary: str(oc.outputs["outcome_summary"]),
			Outputs: oc.outputs,
		},
	}
	out, err := e.host.ValidateOutcome(context.Background(), in)
	if err != nil {
		oc.status = models.NodeRunStatusFailed
		oc.err = prompts.Text(c.graph.LanguageOf(node), prompts.NodeValidationFailed, prompts.Args{"Error": err})
		oc.outputMd = oc.err
		return oc
	}
	if !out.Accept {
		l := c.graph.LanguageOf(node)
		msg := strings.TrimSpace(out.Message)
		if msg == "" {
			msg = prompts.Text(l, prompts.NodeValidationRejected, nil)
		}
		oc.status = models.NodeRunStatusFailed
		oc.err = msg
		if strings.TrimSpace(oc.outputMd) != "" {
			oc.outputMd += "\n\n---\n" + prompts.Text(l, prompts.NodeValidationRejectedNote, prompts.Args{"Reason": msg})
		} else {
			oc.outputMd = prompts.Text(l, prompts.NodeValidationRejectedDetail, prompts.Args{"Reason": msg})
		}
		return oc
	}
	if len(out.OutputsPatch) > 0 {
		if oc.outputs == nil {
			oc.outputs = map[string]any{}
		}
		for k, v := range out.OutputsPatch {
			oc.outputs[k] = v
		}
	}
	return oc
}

// missingOutcomeErr (CAPA A7) picks the failure reason when no adoptable mark
// exists. Evidence triple: Host Peek ∪ StateRun.McpCalls ∪ artifact presence.
// ① true-zero MCP + no artifact → empty surface
// ② MCP evidence but no usable mark → forgot node_complete
// ③ artifact present but corrupt/unadoptable → mark lost
func (e *Engine) missingOutcomeErr(c *execCtx, node *models.Node) prompts.Key {
	hostCalls := e.host.PeekMcpCalls(c.run.ID, node.ID)
	stateCalls := e.currentIterationMcpCalls(c.run.ID, node.ID)
	_, artState := e.host.PeekOutcomeArtifact(c.run.ID)
	return missingOutcomeErr(hostCalls, stateCalls, artState)
}

// missingOutcomeErr is the pure classifier (testable without Engine).
func missingOutcomeErr(hostCalls, stateCalls []models.McpCall, artState mcp.OutcomeArtifactState) prompts.Key {
	if artState == mcp.OutcomeArtifactCorrupt {
		return prompts.NodeOutcomeMarkLost
	}
	hasMCP := len(hostCalls) > 0 || len(stateCalls) > 0
	if !hasMCP && artState == mcp.OutcomeArtifactAbsent {
		return prompts.NodeMcpSurfaceEmpty
	}
	// Adoptable artifacts are handled before this helper; if we still see
	// Adoptable here it means adoption failed unexpectedly — treat as mark lost.
	if artState == mcp.OutcomeArtifactAdoptable {
		return prompts.NodeOutcomeMarkLost
	}
	if hasMCP {
		return prompts.NodeMissingNodeComplete
	}
	return prompts.NodeMcpSurfaceEmpty
}
