package sessionexec

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"strings"
	"time"

	"github.com/cocofhu/grasp/internal/engine/api"
	"github.com/cocofhu/grasp/internal/models"
	"github.com/cocofhu/grasp/internal/prompts"
)

// CompletionStatus is the validated status written by node_complete.
//
//grasp:enum
type CompletionStatus string

const (
	completionSuccess CompletionStatus = "success"
	completionFailed  CompletionStatus = "failed"
)

type completion struct {
	Status  CompletionStatus `json:"status"`
	Summary string           `json:"summary"`
	Error   string           `json:"error"`
	Handoff string           `json:"handoff"`
	Outputs map[string]any   `json:"outputs"`
}

type judgement struct {
	outputs           map[string]any
	products          map[string]models.RunSessionProduct
	handoff, failure  string
	missing           []string
	finished, verdict bool
}

func (e Engine) settle(ctx context.Context, run models.Run, visit models.StateRun, node *models.Node, session api.Session, turn models.RunSessionTurn) (bool, error) {
	receipt, err := session.Result(ctx, turn.TurnID)
	if err != nil {
		return false, err
	}
	if receipt != nil && (receipt.Scope.RunID != run.ID || receipt.Scope.StateRunID != visit.ID ||
		receipt.Scope.NodeID != visit.NodeID || receipt.Scope.TurnID != turn.TurnID) {
		return false, fmt.Errorf("workflow receipt does not belong to its visit")
	}
	terminal := receipt != nil && models.WorkflowTurnStatus(receipt.Status).Terminal()
	if limit := deadline(visit, node); !limit.IsZero() && !time.Now().Before(limit) {
		if !terminal || receipt.SettledAt.After(limit) {
			return e.timeout(ctx, run, visit, node, session)
		}
	}
	if !terminal {
		return true, nil
	}
	judged, err := e.judge(ctx, run, node, session, turn.Kind, receipt)
	if err != nil {
		return false, err
	}
	return false, e.withVisit(ctx, run, visit, func(r *models.Run, v *models.StateRun) (bool, error) {
		command := findTurn(r.SessionFlow, turn.RequestID)
		if command == nil || command.Settled || command.TurnID != turn.TurnID {
			return false, nil
		}
		command.Settled = true
		r.SessionFlow.Products = judged.products
		saveReply(v, receipt.Reply)
		e.applyResult(r, v, node, *command, receipt, judged)
		return true, nil
	})
}

func (e Engine) judge(ctx context.Context, run models.Run, node *models.Node, session api.Session, kind models.RunSessionTurnKind, receipt *api.TurnResult) (judgement, error) {
	j := judgement{products: make(map[string]models.RunSessionProduct)}
	maps.Copy(j.products, run.SessionFlow.Products)
	for _, rev := range receipt.Artifacts {
		// A reordered queue can settle an older write last. Revisions are
		// comparable only within the same artifact in this visit.
		if previous, ok := j.products[rev.Name]; ok && previous.ArtifactID == rev.ArtifactID && previous.Revision >= rev.Revision {
			continue
		}
		j.products[rev.Name] = models.RunSessionProduct{ArtifactID: rev.ArtifactID, Revision: rev.Revision}
	}
	if kind == models.RunSessionTurnReply || kind == models.RunSessionTurnOpening {
		return j, nil
	}
	var mark completion
	if err := json.Unmarshal(receipt.Completion, &mark); err != nil || (mark.Status != completionSuccess && mark.Status != completionFailed) {
		j.missing = append(j.missing, "node_complete")
		return j, nil
	}
	j.finished, j.handoff = true, mark.Handoff
	j.outputs = make(map[string]any, len(mark.Outputs)+4)
	maps.Copy(j.outputs, mark.Outputs)
	j.outputs["outcome_status"], j.outputs["outcome_summary"] = string(mark.Status), mark.Summary
	if mark.Handoff != "" {
		j.outputs["outcome_handoff"] = mark.Handoff
	}
	if mark.Status == completionFailed {
		j.failure = strings.TrimSpace(mark.Error)
		if j.failure == "" {
			j.failure = strings.TrimSpace(mark.Summary)
		}
		if j.failure == "" {
			j.failure = prompts.Text(node.EffectiveLanguage(), prompts.SessionFlowAgentFailed, nil)
		}
		j.verdict = true
	}
	for _, product := range e.Products(run, node) {
		if err := j.checkProduct(ctx, session, product); err != nil {
			return judgement{}, err
		}
	}
	return j, nil
}

func (j *judgement) checkProduct(ctx context.Context, session api.Session, product Product) error {
	ref, present := j.products[product.Name]
	var content string
	if present {
		var err error
		content, present, err = session.ReadArtifact(ctx, api.ArtifactRevision{
			ArtifactID: ref.ArtifactID, Name: product.Name, Revision: ref.Revision,
		})
		if err != nil {
			return err
		}
	}
	if !present {
		if product.Required || product.Verdict != nil {
			j.missing = append(j.missing, product.Name)
		}
		return nil
	}
	text := content
	if product.Render != nil {
		text = product.Render(content)
	}
	j.outputs[product.OutputKey] = text
	if product.JSONKey != "" {
		j.outputs[product.JSONKey] = content
	}
	if product.Verdict != nil {
		if passed, detail := product.Verdict(content); !passed {
			j.failure, j.verdict = detail, true
		}
	}
	return nil
}

func (e Engine) applyResult(run *models.Run, visit *models.StateRun, node *models.Node, turn models.RunSessionTurn, result *api.TurnResult, j judgement) {
	flow := run.SessionFlow
	if turn.Kind == models.RunSessionTurnReply || turn.Kind == models.RunSessionTurnOpening {
		return
	}
	language := node.EffectiveLanguage()
	if j.verdict && len(j.missing) == 0 {
		visit.Outputs = j.outputs
		if j.failure == "" {
			j.failure = prompts.Text(language, prompts.SessionFlowAgentFailed, nil)
		}
		flow.Handoff = j.handoff
		advance(run, visit, node, failOutlet, j.failure, true)
		return
	}
	if j.finished && len(j.missing) == 0 {
		// OutputMd may still contain a previous dialogue reply. Only use
		// this turn's answer when the Agent did not specify content.
		key := string(models.WorkflowOutputKeyContent)
		if _, explicit := j.outputs[key]; !explicit && result.Reply != nil && result.Reply.Error == "" && strings.TrimSpace(result.Reply.Text) != "" {
			j.outputs[key] = result.Reply.Text
		}
		visit.Outputs = j.outputs
		visit.Error = ""
		flow.Handoff = j.handoff
		advance(run, visit, node, passOutlet, "", false)
		return
	}
	kind := turn.Kind
	transport := models.WorkflowTurnStatus(result.Status) != models.WorkflowTurnSucceeded
	if transport && flow.Retries < e.Retries {
		flow.Retries++
		instruction := prompts.SessionFlowResumeAgent
		if kind == models.RunSessionTurnConfirm {
			instruction = prompts.SessionFlowConfirm
		}
		appendFollowup(flow, visit.ID, kind, prompts.Text(language, instruction, nil))
		return
	}
	failure := prompts.Text(language, prompts.SessionFlowMissing, prompts.Args{"Names": strings.Join(j.missing, ", ")})
	if transport && result.Reply != nil && result.Reply.Error != "" {
		failure = result.Reply.Error
	}
	if !transport && flow.Nudges < nudgeLimit(node) {
		flow.Nudges++
		appendFollowup(flow, visit.ID, kind, failure)
		return
	}
	if kind == models.RunSessionTurnConfirm {
		visit.Error = failure
		return
	}
	advance(run, visit, node, failOutlet, failure, false)
}

func appendFollowup(flow *models.RunSessionFlow, id uint, kind models.RunSessionTurnKind, text string) {
	flow.Turns = append(flow.Turns, models.RunSessionTurn{
		RequestID: fmt.Sprintf("visit-%d-followup-%d", id, len(flow.Turns)), Kind: kind,
		Input: &models.CompositeText{Text: text},
	})
}

func nudgeLimit(node *models.Node) int {
	switch value := node.Config["nudgeRetries"].(type) {
	case float64:
		return int(value)
	case int:
		return value
	default:
		return 2
	}
}

func saveReply(visit *models.StateRun, reply *api.TurnReply) {
	if reply == nil {
		return
	}
	if reply.Text != "" {
		visit.OutputMd = reply.Text
	}
	if reply.Usage != nil {
		usage := models.TokenUsage(*reply.Usage)
		visit.Usage = models.AddTokenUsage(visit.Usage, &usage)
	}
	for name, usage := range reply.UsageByModel {
		model := models.ModelTokenUsage{
			InputTokens: usage.InputTokens, OutputTokens: usage.OutputTokens,
			CacheReadTokens: usage.CacheReadTokens, CacheWriteTokens: usage.CacheWriteTokens,
			Source: models.ModelTokenUsageSource(usage.Source), Filled: usage.Filled,
		}
		visit.UsageByModel = models.AddTokenUsageByModel(visit.UsageByModel, models.TokenUsageByModel{name: model})
	}
}
