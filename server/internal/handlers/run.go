package handlers

import (
	"errors"
	"io"
	"net/http"
	"strings"

	"github.com/cocofhu/grasp/internal/apperr"
	"github.com/cocofhu/grasp/internal/engine"
	"github.com/cocofhu/grasp/internal/models"
	"github.com/cocofhu/grasp/internal/services"
	"github.com/gin-gonic/gin"
)

type startRunBody struct {
	Inputs   map[string]any    `json:"inputs"`
	Trigger  string            `json:"trigger"`
	Priority string            `json:"priority"` // high|normal|low; empty → normal
	Tags     []string          `json:"tags"`
	Env      []models.EnvEntry `json:"env"`   // optional run-scoped sandbox env snapshot
	Title    string            `json:"title"` // optional; overrides computeRunTitle when non-blank
	// FirstMessage is the opening chat message (text + attachments) for an
	// clarify-first workflow. The engine delivers it into the clarify node's
	// sandbox once that node parks, so the caller can navigate away at once.
	FirstMessage *firstMessageBody `json:"firstMessage"`
	// PublishedSnapshot selects the home-page start: execute PublishedVersion
	// instead of the latest saved head. Editor, home, and sidebar starts omit it.
	PublishedSnapshot bool `json:"publishedSnapshot"`
	// Launch* is the home composer's optional model for the first clarify
	// visit. All model settings absent keeps the previous start behavior. An empty
	// model id means that Agent's primary model. Pointers distinguish omit
	// from an explicit empty string.
	LaunchConfigurationID *string `json:"launchConfigurationId"`
	LaunchModelID         *string `json:"launchModelId"`
	LaunchReasoningEffort *string `json:"launchReasoningEffort"`
	LaunchServiceTier     *string `json:"launchServiceTier"`
	// Repos picks a subset of the workflow's bound repositories; omitted
	// takes all of them.
	Repos *[]models.RepoChoice `json:"repos"`
}

// firstMessageBody is the opening message as a client sends it: references
// are bare picks that the server validates and resolves.
type firstMessageBody struct {
	Text       string                    `json:"text"`
	Images     []models.PromptImage      `json:"images,omitempty"`
	References []services.ReferenceInput `json:"references,omitempty"`
}

// firstMessage validates the opening message's @ picks against the workflow
// scope. It writes the error response and reports false on failure, so an
// invalid pick never creates a run.
func (h *Handlers) firstMessage(c *gin.Context, workflowID string, b *firstMessageBody) (*models.CompositeText, bool) {
	if b == nil {
		return nil, true
	}
	msg := &models.CompositeText{Text: b.Text, Images: b.Images}
	if len(b.References) == 0 {
		return msg, true
	}
	user, ok := h.soloReady(c)
	if !ok {
		return nil, false
	}
	scope, ok := h.workflowReferenceScope(user, workflowID)
	if !ok {
		c.JSON(http.StatusNotFound, gin.H{"error": "workflow not found"})
		return nil, false
	}
	refs, err := h.Solo.PrepareScopedReferences(c.Request.Context(), scope, b.References)
	if err != nil {
		writeError(c, err)
		return nil, false
	}
	msg.References, msg.ReferenceUser = refs, user
	return msg, true
}

func launchChoiceFromBody(b startRunBody) engine.LaunchChoice {
	if b.LaunchConfigurationID == nil && b.LaunchModelID == nil && b.LaunchReasoningEffort == nil && b.LaunchServiceTier == nil {
		return engine.LaunchChoice{Repos: b.Repos}
	}
	choice := engine.LaunchChoice{Set: true, Repos: b.Repos}
	if b.LaunchConfigurationID != nil {
		choice.ConfigurationID = strings.TrimSpace(*b.LaunchConfigurationID)
	}
	if b.LaunchModelID != nil {
		choice.ModelID = strings.TrimSpace(*b.LaunchModelID)
	}
	if b.LaunchReasoningEffort != nil {
		choice.ReasoningEffort = strings.TrimSpace(*b.LaunchReasoningEffort)
	}
	if b.LaunchServiceTier != nil {
		choice.ServiceTier = strings.TrimSpace(*b.LaunchServiceTier)
	}
	return choice
}

func (h *Handlers) StartRun(c *gin.Context) {
	var b startRunBody
	if err := c.ShouldBindJSON(&b); err != nil && !errors.Is(err, io.EOF) {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid JSON: " + err.Error()})
		return
	}
	trigger, err := models.ResolveTrigger(b.Trigger, models.TriggerManual)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	tags, err := models.NormalizeRunTags(b.Tags)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	launch := launchChoiceFromBody(b)
	firstMessage, ok := h.firstMessage(c, c.Param("id"), b.FirstMessage)
	if !ok {
		return
	}
	var run *models.Run
	if b.PublishedSnapshot {
		run, err = h.Eng.StartRunFromPublishedWithFirstMessage(c.Param("id"), b.Inputs, trigger, b.Priority, tags, b.Env, b.Title, firstMessage, launch)
	} else {
		run, err = h.Eng.StartRunWithFirstMessage(c.Param("id"), b.Inputs, trigger, b.Priority, tags, b.Env, b.Title, firstMessage, launch)
	}
	if err != nil {
		_ = c.Error(err)
		writeErrorStatus(c, http.StatusBadRequest, err)
		return
	}
	if _, ok := h.WF.Get(c.Param("id")); ok {
		payload := map[string]any{
			"workflowId": c.Param("id"),
			"trigger":    trigger,
			"priority":   models.PriorityLabel(run.Priority),
			"runId":      run.ID,
		}
		if len(run.SandboxEnv) > 0 {
			payload["env"] = services.MaskSandboxEnvForAudit(run.SandboxEnv)
		}
		h.recordAudit(services.AuditRecord{
			Actor:        h.auditActorFromContext(c),
			Action:       models.AuditActionRunStart,
			ResourceType: "run",
			ResourceID:   run.ID,
			RunID:        run.ID,
			Outcome:      models.AuditOutcomeOK,
			Summary:      "start run",
			Payload:      payload,
		})
	}
	c.JSON(http.StatusOK, gin.H{"id": run.ID, "status": run.Status, "priority": models.PriorityLabel(run.Priority)})
}

var validRunStatuses = map[string]bool{
	"running":       true,
	"waiting_human": true,
	"queued":        true,
	"completed":     true,
	"failed":        true,
	"cancelled":     true,
}

func parseRunStatuses(raw string) []string {
	if raw == "" {
		return nil
	}
	seen := make(map[string]bool)
	var out []string
	for _, part := range strings.Split(raw, ",") {
		s := strings.TrimSpace(part)
		if s != "" && validRunStatuses[s] && !seen[s] {
			seen[s] = true
			out = append(out, s)
		}
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

func parseRunTags(values ...string) []string {
	seen := make(map[string]struct{})
	out := make([]string, 0)
	for _, raw := range values {
		for _, part := range strings.Split(raw, ",") {
			tag, err := models.NormalizeRunTags([]string{part})
			if err != nil || len(tag) == 0 {
				continue
			}
			if _, ok := seen[tag[0]]; ok {
				continue
			}
			seen[tag[0]] = struct{}{}
			out = append(out, tag[0])
		}
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

func (h *Handlers) ListRuns(c *gin.Context) {
	statuses := parseRunStatuses(c.Query("status"))
	tags := parseRunTags(append(c.QueryArray("tag"), c.Query("tag"))...)
	wf := c.Query("wf")
	sort, order := parseRunListSort(c.Query("sort"), c.Query("order"))
	pg, ok := parsePagination(c)
	if !ok {
		return
	}
	runs, total, err := h.Runs.ListPageByTags(statuses, wf, tags, pg.Page, pg.PageSize, sort, order)
	if err != nil {
		_ = c.Error(err)
		writeError(c, apperr.Wrap(err, http.StatusInternalServerError, apperr.RunReadFailed, "read run: "+err.Error(), map[string]any{"detail": err.Error()}))
		return
	}
	current := h.runCurrentNodes(runs)
	ids := make([]string, 0, len(runs))
	for _, r := range runs {
		ids = append(ids, r.ID)
	}
	exempt := h.Sbx.RunsIdleReclaimExempt(ids)
	items := make([]gin.H, 0, len(runs))
	for _, r := range runs {
		cn, ok := current[r.ID]
		item := runSummaryDTO(r, cn.Name)
		item["lastActivityAt"] = services.RunLastActivity(r)
		if ok {
			item["currentNode"] = cn
		}
		if exempt[r.ID] {
			item["idleReclaimExempt"] = true
		}
		items = append(items, item)
	}
	c.JSON(http.StatusOK, paginatedResponse(items, int(total), pg.Page, pg.PageSize))
}

// parseRunListSort returns whitelist sort/order for ListRuns.
// Both must be valid as a pair; otherwise empty strings signal default order.
func parseRunListSort(sort, order string) (string, string) {
	sort = strings.TrimSpace(sort)
	order = strings.ToLower(strings.TrimSpace(order))
	switch sort {
	case "started_at", "priority", "last_activity":
	default:
		return "", ""
	}
	switch order {
	case "asc", "desc":
		return sort, order
	default:
		return "", ""
	}
}

func (h *Handlers) GetRun(c *gin.Context) {
	run, ok := h.Runs.Get(c.Param("id"))
	if !ok {
		c.JSON(http.StatusNotFound, gin.H{"error": "not found"})
		return
	}
	c.JSON(http.StatusOK, h.runDetailDTO(run))
}

func (h *Handlers) CancelRun(c *gin.Context) {
	runID := c.Param("id")
	run, ok := h.Runs.Get(runID)
	if !ok {
		c.JSON(http.StatusNotFound, gin.H{"error": "not found"})
		return
	}
	actor := h.auditActorFromContext(c)
	if err := h.Eng.Cancel(runID); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	h.recordAudit(services.AuditRecord{
		Actor:        actor,
		Action:       models.AuditActionRunCancel,
		ResourceType: "run",
		ResourceID:   runID,
		RunID:        runID,
		Outcome:      models.AuditOutcomeOK,
		Summary:      "cancel run",
		Payload:      map[string]any{"workflowId": run.WorkflowID, "runId": runID},
	})
	c.JSON(http.StatusOK, gin.H{"status": "cancelled"})
}

// DeleteRun hard-deletes a completed/failed/cancelled run and its associated
// data. Missing id → 404; non-deletable status → 409; success → 200
// {status:deleted} (aligned with DeleteWorkflow). Permission matches
// cancel/resume (same /api session auth).
func (h *Handlers) DeleteRun(c *gin.Context) {
	if err := h.Runs.Delete(c.Param("id")); err != nil {
		switch {
		case errors.Is(err, services.ErrRunNotFound):
			c.JSON(http.StatusNotFound, gin.H{"error": "not found"})
		case errors.Is(err, services.ErrRunNotDeletable):
			c.JSON(http.StatusConflict, gin.H{"error": err.Error()})
		default:
			_ = c.Error(err)
			c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		}
		return
	}
	c.JSON(http.StatusOK, gin.H{"status": "deleted"})
}

type updateRunPriorityBody struct {
	Priority string `json:"priority"`
}

// UpdateRunPriority changes the admission priority of a non-terminal run.
// Permission matches cancel/resume (same /api session auth). Terminal runs
// (completed/failed/cancelled) are rejected with a clear error.
func (h *Handlers) UpdateRunPriority(c *gin.Context) {
	runID := c.Param("id")
	if _, ok := h.Runs.Get(runID); !ok {
		c.JSON(http.StatusNotFound, gin.H{"error": "not found"})
		return
	}
	var b updateRunPriorityBody
	if err := c.ShouldBindJSON(&b); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid JSON: " + err.Error()})
		return
	}
	run, err := h.Eng.UpdateRunPriority(runID, b.Priority)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"id":       run.ID,
		"status":   run.Status,
		"priority": models.PriorityLabel(run.Priority),
	})
}

type updateRunTitleBody struct {
	Title string `json:"title"`
}

// UpdateRunTitle writes a run's display title. Same session auth as priority.
// Blank and over-long titles are rejected without truncation. Terminal runs
// are allowed. Missing runs are 404.
func (h *Handlers) UpdateRunTitle(c *gin.Context) {
	runID := c.Param("id")
	if _, ok := h.Runs.Get(runID); !ok {
		c.JSON(http.StatusNotFound, gin.H{"error": "not found"})
		return
	}
	var b updateRunTitleBody
	if err := c.ShouldBindJSON(&b); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid JSON: " + err.Error()})
		return
	}
	run, err := h.Eng.UpdateRunTitle(runID, b.Title)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"id":    run.ID,
		"title": run.Title,
	})
}

// SetRunKeepAlive handles PUT /api/runs/:id/keep-alive.
func (h *Handlers) SetRunKeepAlive(c *gin.Context) {
	runID := c.Param("id")
	if _, ok := h.Runs.Get(runID); !ok {
		c.JSON(http.StatusNotFound, gin.H{"error": "not found"})
		return
	}
	on, ok := bindKeepAlive(c)
	if !ok {
		return
	}
	if err := h.Sbx.SetRunKeepAlive(runID, on); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"id": runID, "keepAlive": on})
}

type resumeRunBody struct {
	// NodeID chooses where to continue; empty resumes from the node that failed.
	NodeID string `json:"nodeId"`
}

// ResumeRun continues a failed/cancelled run from a node (default: the failed
// one), reusing everything the original run already produced.
func (h *Handlers) ResumeRun(c *gin.Context) {
	var b resumeRunBody
	if err := c.ShouldBindJSON(&b); err != nil && !errors.Is(err, io.EOF) {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid JSON: " + err.Error()})
		return
	}
	runID := c.Param("id")
	if _, ok := h.Runs.Get(runID); !ok {
		c.JSON(http.StatusNotFound, gin.H{"error": "not found"})
		return
	}
	if err := h.Eng.ResumeFrom(runID, b.NodeID); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"status": "resumed"})
}

func (h *Handlers) RunVariables(c *gin.Context) {
	c.JSON(http.StatusOK, h.Runs.Variables(c.Param("id")))
}

func (h *Handlers) RunArtifacts(c *gin.Context) {
	c.JSON(http.StatusOK, h.Arts.ByRun(c.Param("id")))
}

// writeNodeEventsLiveReadErr returns HTTP 200 with an explicit unavailable marker
// so browsers do not log Failed to load resource for expected transient bridge
// failures while a live sandbox is registered. Callers distinguish this from
// a genuine empty timeline via unavailable=true (never a silent empty success).
func writeNodeEventsLiveReadErr(c *gin.Context, paginated bool) {
	body := gin.H{
		"events":      []models.AcpEvent{},
		"live":        false,
		"unavailable": true,
		"error":       "live event log read failed",
	}
	if paginated {
		body["nextCursor"] = ""
		body["hasMore"] = false
	}
	c.JSON(http.StatusOK, body)
}

// NodeEvents returns a run node's agent event log. While the node is executing
// it is read live from its sandbox (so it survives a UI refresh / re-entry);
// once the sandbox is gone it falls back to the node's persisted final snapshot.
// When a live sandbox is registered but the bridge read fails, the handler
// returns HTTP 200 with unavailable=true so the UI can show a rehydrate failure
// without polluting the browser console with 502 Failed to load resource.
// The first (non-cursor) request also carries task (omitempty): the task
// preview of the node's latest visit, as on the takeover conversation and
// the run detail currentNode. Paginated requests (cursor or limit) omit it.
func (h *Handlers) NodeEvents(c *gin.Context) {
	runID := c.Param("id")
	nodeID := c.Param("nodeId")
	cp, ok := parseCursorPagination(c)
	if !ok {
		return
	}
	if !cp.Active {
		ev, live, err := h.Eng.LiveNodeEvents(c.Request.Context(), runID, nodeID)
		if err != nil {
			_ = c.Error(err)
			writeNodeEventsLiveReadErr(c, false)
			return
		}
		out := gin.H{"events": ev, "live": live}
		if !live {
			out["events"] = []models.AcpEvent{}
			if sr, ok := h.Runs.StateRun(runID, nodeID); ok {
				out["events"] = previewPromptEvents(sr.Events)
			}
		}
		// task: the first (non-cursor) request only; cursor pages omit it.
		if r, ok := h.Runs.Get(runID); ok {
			if t := h.latestVisitTask(r, h.Runs.TaskStates(runID), nodeID); t != "" {
				out["task"] = t
			}
		}
		c.JSON(http.StatusOK, out)
		return
	}

	ev, next, hasMore, live, err := h.Eng.LiveNodeEventsPage(c.Request.Context(), runID, nodeID, cp.Cursor, cp.Limit)
	if err != nil {
		_ = c.Error(err)
		writeNodeEventsLiveReadErr(c, true)
		return
	}
	if live {
		c.JSON(http.StatusOK, gin.H{"events": ev, "nextCursor": next, "hasMore": hasMore, "live": true})
		return
	}
	if sr, ok := h.Runs.StateRun(runID, nodeID); ok {
		ev, next, hasMore := pagePersistedEvents(previewPromptEvents(sr.Events), cp.Cursor, cp.Limit)
		c.JSON(http.StatusOK, gin.H{"events": ev, "nextCursor": next, "hasMore": hasMore, "live": false})
		return
	}
	c.JSON(http.StatusOK, gin.H{"events": []models.AcpEvent{}, "nextCursor": "", "hasMore": false, "live": false})
}

// deriveCurrentNodeState upgrades a parked manual node (waiting_human) to
// busy while its manual session (review / takeover / clarify) has a turn
// running in the bridge; the UI offers Stop for busy. Auto (running) and
// stopping states are never busy.
func deriveCurrentNodeState(cn services.CurrentNode, sessionBusy func() bool) services.CurrentNode {
	if cn.Mode == models.NodeModeManual && cn.State == engine.NodeStateWaitingHuman && sessionBusy() {
		cn.State = engine.NodeStateBusy
	}
	return cn
}

// runCurrentNodes is the single currentNode derivation shared by the run
// list (runSummary) and the run detail: services.CurrentNodes plus the
// engine-only busy upgrade of a manual session with a running turn.
func (h *Handlers) runCurrentNodes(runs []models.Run) map[string]services.CurrentNode {
	out := h.Runs.CurrentNodes(runs)
	for id, cn := range out {
		runID := id
		nodeID := cn.ID
		out[id] = deriveCurrentNodeState(cn, func() bool {
			return h.Eng != nil && h.Eng.ManualSessionBusy(runID, nodeID)
		})
	}
	return out
}
