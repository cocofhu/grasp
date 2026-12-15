package sessionexec

import (
	"context"
	"encoding/json"
	"maps"
	"slices"
	"strings"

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
	supplement        map[string]models.RunSessionProduct
	handoff, failure  string
	missing           []string
	finished, verdict bool
}

func (e Engine) settle(ctx context.Context, run models.Run, visit models.StateRun, node *models.Node, session api.Session, turn models.RunSessionTurn, receipt *api.TurnResult) (bool, error) {
	elapsed := turnElapsed(receipt.StartedAt, receipt.SettledAt)
	if turn.VerdictPending {
		elapsed = 0 // Already charged when the automatic turn finished.
	}
	if elapsed > e.remaining(run.SessionFlow, node) {
		return e.timeout(ctx, run, visit, node, session)
	}
	hold := turn.Kind == models.RunSessionTurnAutomatic && pendingSupplement(run.SessionFlow)
	var judged judgement
	if !hold {
		var err error
		judged, err = e.judge(ctx, run, node, session, turn.Kind, receipt)
		if err != nil {
			return false, err
		}
	}
	return false, e.withVisit(ctx, run, visit, func(r *models.Run, v *models.StateRun) (bool, error) {
		command := findTurn(r.SessionFlow, turn.RequestID)
		if command == nil || command.Settled || command.TurnID != turn.TurnID {
			return false, nil
		}
		if command.VerdictPending != turn.VerdictPending {
			return false, nil
		}
		// A supplement can arrive between the initial run read and the worker's
		// terminal write. Only the verdict waits for those accepted inputs.
		if command.Kind == models.RunSessionTurnAutomatic && pendingSupplement(r.SessionFlow) {
			if command.VerdictPending {
				return false, nil
			}
			r.SessionFlow.AgentElapsed += elapsed
			command.VerdictPending = true
			return true, nil
		}
		if hold {
			return false, nil // Another driver drained the tail. Judge on the next read.
		}
		finished := *command
		command.Settled, command.VerdictPending = true, false
		command.SupplementalProducts = judged.supplement
		if receipt.NotDispatched && command.Kind != models.RunSessionTurnAutomatic {
			retainTask(command, node)
		} else {
			clearInput(command)
		}
		r.SessionFlow.AgentElapsed += elapsed
		r.SessionFlow.Products = judged.products
		saveReply(v, receipt.Reply)
		e.applyResult(r, v, node, finished, receipt, judged)
		// applyResult may just have enqueued a retry. Move the task once,
		// leaving no stale copy after that retry is dispatched.
		if receipt.NotDispatched {
			passUndeliveredInstruction(r.SessionFlow.Turns, node)
		}
		return true, nil
	})
}

func mergeProducts(products map[string]models.RunSessionProduct, artifacts []api.ArtifactRevision) {
	for _, rev := range artifacts {
		// A reordered queue can settle an older write last. Revisions are
		// comparable only within the same artifact in this visit.
		if previous, ok := products[rev.Name]; ok && previous.ArtifactID == rev.ArtifactID && previous.Revision >= rev.Revision {
			continue
		}
		products[rev.Name] = models.RunSessionProduct{ArtifactID: rev.ArtifactID, Revision: rev.Revision}
	}
}

func (e Engine) judge(ctx context.Context, run models.Run, node *models.Node, session api.Session, kind models.RunSessionTurnKind, receipt *api.TurnResult) (judgement, error) {
	j := judgement{products: make(map[string]models.RunSessionProduct)}
	maps.Copy(j.products, run.SessionFlow.Products)
	if kind == models.RunSessionTurnReply && !node.Caps.Clarify() {
		// A supplement may veto a pass, but cannot complete the visit,
		// supply missing primary products or replace an explicit failure.
		if len(receipt.Artifacts) != 0 {
			j.supplement = make(map[string]models.RunSessionProduct)
			mergeProducts(j.supplement, receipt.Artifacts)
		}
		return j, nil
	}
	mergeProducts(j.products, receipt.Artifacts)
	if kind == models.RunSessionTurnReply || kind == models.RunSessionTurnOpening {
		return j, nil
	}
	j.readCompletion(node, receipt.Completion)
	if j.verdict {
		return j, nil
	}
	if !j.finished {
		// Preserve stop and dispatch semantics when there is no committed
		// outcome. An available review can still veto a nudge or retry.
		if receipt.UserStopped || receipt.NotDispatched {
			return j, nil
		}
		if len(j.products) == 0 && !slices.ContainsFunc(run.SessionFlow.Turns, func(t models.RunSessionTurn) bool {
			return len(t.SupplementalProducts) != 0
		}) {
			return j, nil
		}
	}
	products, err := e.Products(ctx, run, node)
	if err != nil {
		return judgement{}, err
	}
	for _, product := range products {
		if !j.finished && product.Verdict == nil {
			continue
		}
		if err := j.checkProduct(ctx, session, product, run.SessionFlow.Turns); err != nil {
			return judgement{}, err
		}
	}
	return j, nil
}

func (j *judgement) readCompletion(node *models.Node, raw []byte) {
	var mark completion
	j.outputs = make(map[string]any)
	if err := json.Unmarshal(raw, &mark); err != nil || (mark.Status != completionSuccess && mark.Status != completionFailed) {
		j.missing = append(j.missing, "node_complete")
		return
	}
	j.finished, j.handoff = true, mark.Handoff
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
}

func (j *judgement) checkProduct(ctx context.Context, session api.Session, product Product, turns []models.RunSessionTurn) error {
	primary := j.products[product.Name]
	if err := j.checkRevision(ctx, session, product, primary); err != nil {
		return err
	}
	// A missing primary still blocks success. It must not hide a failing
	// supplement that arrived before the primary was judged.
	if product.Verdict == nil || j.verdict {
		return nil
	}
	for _, turn := range turns {
		ref, ok := turn.SupplementalProducts[product.Name]
		if !ok || (ref.ArtifactID == primary.ArtifactID && ref.Revision <= primary.Revision) {
			continue
		}
		if err := j.checkRevision(ctx, session, product, ref); err != nil {
			return err
		}
		if j.verdict {
			break
		}
	}
	return nil
}

func (j *judgement) checkRevision(ctx context.Context, session api.Session, product Product, ref models.RunSessionProduct) error {
	present := ref.ArtifactID != ""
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
		if j.finished && (product.Required || product.Verdict != nil) {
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
	// A nudge for another product could overwrite the failed revision in
	// this visit. Route the failure before considering missing products.
	if j.verdict {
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
		recordWorkingBranch(run, j.outputs["branches"])
		visit.Error = ""
		flow.Handoff = j.handoff
		advance(run, visit, node, passOutlet, "", false)
		return
	}
	kind := turn.Kind
	// A committed outcome wins above. An interrupted confirmation without
	// an outcome must be authorized again, even after a process restart.
	if result.UserStopped {
		if kind == models.RunSessionTurnAutomatic {
			// An automatic visit has no human confirmation action. Leave it at
			// the current node for an explicit retry, with no automatic rollback.
			advance(run, visit, node, "", prompts.Text(language, prompts.StatusTurnStopped, nil), false)
		}
		return
	}
	if kind == models.RunSessionTurnConfirm && result.NotDispatched && models.WorkflowTurnStatus(result.Status) == models.WorkflowTurnSucceeded {
		// A local context command did not authorize an Agent to finish.
		return
	}
	transport := models.WorkflowTurnStatus(result.Status) != models.WorkflowTurnSucceeded
	if transport && flow.Retries < e.Retries {
		flow.Retries++
		appendRetry(flow, node, turn, result)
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

// Run.Branch summarizes a single repository. Keep per-repository outputs
// on the visit if the run has more than one repository.
func recordWorkingBranch(run *models.Run, raw any) {
	if len(run.Repos) != 1 {
		return
	}
	if encoded, ok := raw.(string); ok {
		if json.Unmarshal([]byte(encoded), &raw) != nil {
			return
		}
	}
	branches, _ := raw.(map[string]any)
	repo := run.Repos[0]
	for _, name := range []string{repo.RepoDirName, repo.Name, repo.ProjectID} {
		branch, _ := branches[name].(string)
		if name != "" && strings.TrimSpace(branch) != "" {
			run.Branch = strings.TrimSpace(branch)
			return
		}
	}
}

func appendRetry(flow *models.RunSessionFlow, node *models.Node, turn models.RunSessionTurn, result *api.TurnResult) {
	if result.NotDispatched && turn.Input != nil {
		// Replay the frozen input only if the provider proved that it never
		// called the Agent. Keep the new delivery out of the user transcript.
		flow.Turns = append(flow.Turns, models.RunSessionTurn{
			RequestID: models.WorkflowFollowupRequest(flow.VisitID, len(flow.Turns)), Kind: turn.Kind,
			Input: turn.Input, Annotations: turn.Annotations, Instruction: turn.Instruction, InstructionImages: turn.InstructionImages,
			Confirmation: turn.Confirmation,
		})
		return
	}
	instruction := prompts.SessionFlowResumeAgent
	if turn.Kind == models.RunSessionTurnConfirm {
		instruction = prompts.SessionFlowConfirm
	}
	appendFollowup(flow, flow.VisitID, turn.Kind, prompts.Text(node.EffectiveLanguage(), instruction, nil))
}

func appendFollowup(flow *models.RunSessionFlow, id uint, kind models.RunSessionTurnKind, text string) {
	flow.Turns = append(flow.Turns, models.RunSessionTurn{
		RequestID: models.WorkflowFollowupRequest(id, len(flow.Turns)), Kind: kind,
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
