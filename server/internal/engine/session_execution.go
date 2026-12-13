package engine

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/rs/zerolog/log"

	"github.com/cocofhu/grasp/internal/apperr"
	"github.com/cocofhu/grasp/internal/blob"
	engineapi "github.com/cocofhu/grasp/internal/engine/api"
	"github.com/cocofhu/grasp/internal/engine/internal/sessionexec"
	"github.com/cocofhu/grasp/internal/lang"
	"github.com/cocofhu/grasp/internal/mcp"
	"github.com/cocofhu/grasp/internal/models"
	"github.com/cocofhu/grasp/internal/nodereg"
	nodeapi "github.com/cocofhu/grasp/internal/nodereg/api"
	"github.com/cocofhu/grasp/internal/prompts"
	runtimeapi "github.com/cocofhu/grasp/internal/runtime/api"
)

var (
	errServerHalting = apperr.New(http.StatusServiceUnavailable, apperr.ServerHalting, "server is shutting down", nil)
	errEmptyReply    = apperr.New(http.StatusBadRequest, apperr.ReplyContentRequired, "text, images, or annotations required", nil)
)

const unattributedWorkflowOwner = "system:workflow"

// SessionRunRecords is the run repository's workflow execution boundary.
type SessionRunRecords interface {
	sessionexec.Records
	RequeueInterrupted(context.Context) error
	PendingCloses(context.Context) ([]models.Run, error)
}

func (e *Engine) sessionDriver() sessionexec.Engine {
	return sessionexec.Engine{
		Records: e.SessionRecords, Sessions: e.Sessions,
		Prepare: e.sessionPrompt, Control: e.sessionControl, Products: e.sessionProducts,
		Changed: e.sessionChanged, Terminal: e.sessionFinished, Halted: e.IsHalted,
		Retries: int(e.autoRetryMax.Load()), HardCap: e.AgentNodeHardCap,
	}
}

// CancelClarifyTurn interrupts the active turn while preserving its queue.
func (e *Engine) CancelClarifyTurn(runID, nodeID string) error {
	ctx := context.Background()
	run, _, err := e.SessionRecords.Read(ctx, runID)
	if err != nil {
		return err
	}
	if run.Status.IsTerminal() || run.SessionFlow == nil || run.SessionFlow.NodeID != nodeID || run.SessionID == "" {
		return prompts.NewError(prompts.SessionFlowVisitChanged, nil)
	}
	session, err := e.Sessions.Get(ctx, run.SessionID)
	if err != nil {
		return err
	}
	queue, ok := session.(engineapi.QueueSession)
	if !ok {
		return prompts.NewError(prompts.SessionFlowVisitChanged, nil)
	}
	return queue.CancelTurn(ctx, false)
}

// Cancel closes the session after recording a durable terminal transition.
func (e *Engine) Cancel(runID string) error {
	return e.sessionDriver().Cancel(context.Background(), runID)
}

// ResumeFrom retries a failed session visit via normal queue admission.
func (e *Engine) ResumeFrom(runID, nodeID string) error {
	if e.IsHalted() {
		return errServerHalting
	}
	err := e.sessionDriver().Retry(context.Background(), runID, nodeID)
	if err == nil {
		e.signalDispatch()
	}
	return err
}

func (e *Engine) executeSessionRun(id string) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go func() {
		select {
		case <-e.stop:
			cancel()
		case <-ctx.Done():
		}
	}()
	err := e.sessionDriver().Drive(ctx, id)
	if err == nil {
		return
	}
	if errors.Is(err, engineapi.ErrSessionCapacity) {
		e.deferSessionAdmission(id)
	} else if !errors.Is(err, context.Canceled) {
		log.Warn().Err(err).Str("run", id).Msg("workflow session drive deferred")
		time.Sleep(250 * time.Millisecond)
	}
	res := e.db.Model(&models.Run{}).
		Where("id = ? AND execution_version = ? AND status = ?", id, models.RunExecutionSession, models.RunStatusRunning).
		Update("status", models.RunStatusQueued)
	logDB(res, id, "requeue session execution")
	if res.Error == nil && res.RowsAffected != 0 {
		e.sessionChanged(models.Run{ID: id, Status: models.RunStatusQueued})
	}
}

func (e *Engine) reconcileSessionRuns() {
	if e.SessionRecords == nil {
		return
	}
	if err := e.SessionRecords.RequeueInterrupted(context.Background()); err != nil {
		log.Warn().Err(err).Msg("requeue interrupted session runs")
	}
}

func (e *Engine) recoverSessionCloses(ctx context.Context) {
	if e.Sessions == nil || e.SessionRecords == nil {
		return
	}
	pending, err := e.SessionRecords.PendingCloses(ctx)
	if err != nil {
		log.Warn().Err(err).Msg("load cancelled workflow sessions")
		return
	}
	driver := e.sessionDriver()
	for _, run := range pending {
		if run.SessionFlow == nil || !run.SessionFlow.CloseQueued {
			continue
		}
		if err := driver.CloseCancelled(ctx, run); err != nil {
			log.Warn().Err(err).Str("run", run.ID).Msg("close cancelled workflow session")
		}
	}
}

func (e *Engine) sessionPrompt(run models.Run, node *models.Node) (models.CompositeText, error) {
	c, err := e.loadCtx(run.ID)
	if err != nil {
		return models.CompositeText{}, err
	}
	language := run.Graph.LanguageOf(node)
	template, _ := node.Config["prompt"].(string)
	in := models.CompositeText{Text: e.interpolate(c, template), Images: collectPromptVarImages(c, template)}
	if handoff := run.SessionFlow.Handoff; handoff != "" {
		in.Text += "\n\n" + prompts.Text(language, prompts.SessionFlowHandoff, prompts.Args{"Detail": handoff})
	}
	vars := make(map[string]string, len(c.vars))
	if node.Caps.Clarify() {
		for k, v := range c.vars {
			if !models.IsBlankVar(v) {
				vars[k] = models.VarDisplayText(v)
			}
		}
	}
	instructions := runtimeapi.Prompt{Language: language, Vars: vars, Repos: run.Repos, Targets: run.Graph.HandoffTargets(node), Caps: node.Caps}
	in.Text += instructions.Instructions()
	if node.Caps.Clarify() {
		in.Text += prompts.Text(language, prompts.ContractClarifyOpenSuffix, nil)
	} else {
		in.Text += "\n\n" + prompts.Text(language, prompts.SessionFlowAuto, nil)
	}
	return in, nil
}

func (e *Engine) sessionControl(run models.Run, node *models.Node) (string, map[string]any, error) {
	c, err := e.loadCtx(run.ID)
	if err != nil {
		return "", nil, err
	}
	provider, ok := nodereg.Lookup(node.Type)
	if !ok || provider.Execute == nil {
		return "", nil, prompts.NewError(prompts.NodeNoExecutor, prompts.Args{"Type": node.Type})
	}
	var result nodeapi.Result
	provider.Execute(context.Background(), nodeapi.Visit{
		Config: node.Config, Vars: c.vars,
		Language: func(context.Context) lang.Tag { return run.Graph.LanguageOf(node) },
		OutputCard: func(_ context.Context, index int, template string) (map[string]any, bool) {
			return e.buildOutputCard(c, index, template)
		},
		Complete: func(_ context.Context, out nodeapi.Result) { result = out },
	})
	return result.Markdown, result.Outputs, nil
}

func (e *Engine) sessionProducts(run models.Run, node *models.Node) []sessionexec.Product {
	language := run.Graph.LanguageOf(node)
	plan, _ := e.store.Get(run.ID, mcp.PlanArtifactName)
	required := make(map[string]bool)
	for _, schema := range nodereg.RequiredSchemas(node.Caps, e.runWorkKind(run.ID)) {
		required[schema.Name] = true
	}
	var products []sessionexec.Product
	for _, schema := range nodereg.DeclaredSchemas(node.Caps) {
		product := sessionexec.Product{
			Name: schema.ArtifactName, OutputKey: schema.OutputKey(), JSONKey: schema.Name + "_json",
			Required: required[schema.Name],
		}
		if schema.Render != nil {
			product.Render = func(body string) string { return schema.Render(language, body) }
		}
		if schema.Verdict != nil {
			product.Verdict = func(body string) (bool, string) { return schema.Verdict(language, body, plan) }
		}
		products = append(products, product)
	}
	return products
}

// Reply submits a user message or confirmation to the current visit.
func (e *Engine) Reply(runID, nodeID, key, text string, images []models.PromptImage, annotations []models.ReactAnnotation, refs []models.MessageReference, confirm, abort bool) error {
	if e.IsHalted() {
		return errServerHalting
	}
	text = strings.TrimSpace(text)
	hasInput := text != "" || len(images) != 0 || len(refs) != 0 || len(annotations) != 0
	if !hasInput {
		if !confirm {
			return errEmptyReply
		}
		text = prompts.Text(e.nodeLanguageOf(runID, nodeID), prompts.EngineConfirmAndContinue, nil)
	}
	ctx := context.Background()
	images, err := blob.IngestPromptImages(ctx, e.blobs, images)
	if err != nil {
		return err
	}
	err = e.sessionDriver().Reply(ctx, runID, sessionexec.Reply{
		NodeID: nodeID, ClientID: key, Confirm: confirm, Abort: abort, UserConfirmation: confirm && hasInput,
		Input: models.CompositeText{Text: text, Images: images, References: refs}, Annotations: annotations,
	})
	if err == nil {
		e.signalDispatch()
	}
	return err
}

func (e *Engine) sessionChanged(run models.Run) {
	msg, _ := json.Marshal(map[string]any{"type": "status", "runId": run.ID, "status": run.Status})
	e.broker.Publish(run.ID, msg)
}

func (e *Engine) sessionFinished(run models.Run) {
	if run.Status == models.RunStatusFailed {
		e.writeRunErrorArtifact(run.ID, "")
	}
	e.recordTerminalAudit(run.ID, run.Status)
}
