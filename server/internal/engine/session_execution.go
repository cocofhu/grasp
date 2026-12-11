package engine

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"github.com/cocofhu/grasp/internal/blob"
	engineapi "github.com/cocofhu/grasp/internal/engine/api"
	"github.com/cocofhu/grasp/internal/engine/internal/sessionexec"
	"github.com/cocofhu/grasp/internal/lang"
	"github.com/cocofhu/grasp/internal/mcp"
	"github.com/cocofhu/grasp/internal/models"
	"github.com/cocofhu/grasp/internal/nodereg"
	nodeapi "github.com/cocofhu/grasp/internal/nodereg/api"
	"github.com/cocofhu/grasp/internal/prompts"
	"github.com/rs/zerolog/log"
)

const unattributedWorkflowOwner = "system:workflow"

// SessionRunRecords is the run repository's workflow execution boundary.
type SessionRunRecords interface {
	sessionexec.Records
	RequeueInterrupted(context.Context) error
	PendingCloses(context.Context) ([]models.Run, error)
}

func (e *Engine) chooseSessionExecution(run *models.Run, owner string) {
	if e.Sessions == nil || e.SessionRecords == nil || e.SessionRunsEnabled == nil || !e.SessionRunsEnabled() || !sessionexec.Compatible(run.Graph) {
		return
	}
	start := run.Graph.StartNode()
	if start == nil {
		return
	}
	if owner == "" {
		owner = unattributedWorkflowOwner
	}
	run.ExecutionVersion = models.RunExecutionSession
	run.SessionFlow = &models.RunSessionFlow{Owner: owner, NodeID: start.ID}
}

func (e *Engine) executionVersion(runID string) (models.RunExecutionVersion, error) {
	var r models.Run
	err := e.db.Select("execution_version").Take(&r, "id = ?", runID).Error
	return r.ExecutionVersion, err
}

func (e *Engine) isSessionRun(id string) bool {
	version, err := e.executionVersion(id)
	return err == nil && version == models.RunExecutionSession
}

func (e *Engine) sessionDriver() sessionexec.Engine {
	return sessionexec.Engine{
		Records: e.SessionRecords, Sessions: e.Sessions,
		Prepare: e.sessionPrompt, Control: e.sessionControl, Products: e.sessionProducts,
		Changed: e.sessionChanged, Terminal: e.sessionFinished, Halted: e.IsHalted,
		Retries: int(e.autoRetryMax.Load()),
	}
}

func (e *Engine) sessionQueue(ctx context.Context, runID, nodeID string) (engineapi.QueueSession, bool, error) {
	var run models.Run
	if err := e.db.Select("execution_version", "session_id", "session_flow", "status").Take(&run, "id = ?", runID).Error; err != nil {
		return nil, false, nil
	}
	if run.ExecutionVersion != models.RunExecutionSession {
		return nil, false, nil
	}
	if run.Status.IsTerminal() || run.SessionFlow == nil || run.SessionFlow.NodeID != nodeID || run.SessionID == "" || e.Sessions == nil {
		return nil, true, prompts.NewError(prompts.SessionFlowVisitChanged, nil)
	}
	session, err := e.Sessions.Get(ctx, run.SessionID)
	if err != nil {
		return nil, true, err
	}
	queue, ok := session.(engineapi.QueueSession)
	if !ok {
		return nil, true, errReviewSessionMissing
	}
	return queue, true, nil
}

func (e *Engine) executeSessionRun(id string) {
	gen, ok := e.acquireExecuteSlot(id)
	if !ok {
		return
	}
	defer e.endExecute(id, gen)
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

func (e *Engine) sessionReply(runID, nodeID, key, text string, images []models.PromptImage, annotations []models.ReactAnnotation, refs []models.MessageReference, confirm, retry, abort bool) error {
	if e.IsHalted() {
		return errServerHalting
	}
	if retry {
		return prompts.NewError(prompts.SessionFlowVisitChanged, nil)
	}
	text = strings.TrimSpace(text)
	if text == "" && len(images) == 0 && len(refs) == 0 && len(annotations) == 0 {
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
		NodeID: nodeID, ClientID: key, Confirm: confirm, Abort: abort,
		Input: models.CompositeText{Text: text, Images: images, References: refs}, Annotations: annotations,
	})
	if err == nil {
		e.signalDispatch()
	}
	return err
}

func (e *Engine) routeReactReply(owner, runID, nodeID, text string, images []models.PromptImage, picks []models.ReactAnnotation, confirm, retry, abort bool, key string, refs ...models.MessageReference) error {
	if e.isSessionRun(runID) {
		return e.sessionReply(runID, nodeID, key, text, images, picks, refs, confirm, retry, abort)
	}
	return e.reactReply(owner, runID, nodeID, text, images, picks, confirm, retry, abort, key, refs...)
}

func (e *Engine) sessionChanged(run models.Run) {
	msg, _ := json.Marshal(map[string]any{"type": "status", "runId": run.ID, "status": run.Status})
	e.broker.Publish(run.ID, msg)
}

func (e *Engine) sessionFinished(run models.Run) {
	e.forgetActivity(run.ID)
	if run.Status == models.RunStatusFailed {
		e.writeRunErrorArtifact(run.ID, "")
	}
	e.recordTerminalAudit(run.ID, run.Status)
}
