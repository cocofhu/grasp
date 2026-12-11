package engine

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	previewapi "github.com/cocofhu/grasp/internal/preview/api"

	"github.com/cocofhu/grasp/internal/apperr"
	"github.com/cocofhu/grasp/internal/blob"
	"github.com/cocofhu/grasp/internal/lang"
	"github.com/cocofhu/grasp/internal/mcp"
	"github.com/cocofhu/grasp/internal/models"
	"github.com/cocofhu/grasp/internal/prompts"
	"github.com/cocofhu/grasp/internal/runtime"

	"github.com/google/uuid"
	"github.com/rs/zerolog/log"
	"gorm.io/gorm"
)

// ErrLiveOpen blocks 确认并流转 while Live variant previews are still in
// source (a session not yet accepted or discarded, or leftover markers).
var ErrLiveOpen = apperr.New(http.StatusConflict, apperr.LiveOpen, "some Live variants are neither adopted nor discarded", nil)

// ErrLiveScanFailed blocks confirm when Live is on but the worktree cannot
// be scanned. Fail closed so leftover data-grasp-live markers cannot ship.
var ErrLiveScanFailed = apperr.New(http.StatusConflict, apperr.LiveScanFailed, "could not verify that the Live markers were cleared", nil)

// ErrLiveDisabled means the node is not a supported IP-direct node with Live on.
var ErrLiveDisabled = apperr.New(http.StatusBadRequest, apperr.LiveDisabled, "Live variants are not enabled for this node", nil)

// ErrLiveBusy rejects a replacing page generate while the agent is still
// working on a candidate set.
var ErrLiveBusy = apperr.New(http.StatusConflict, apperr.LiveBusy, "this candidate is still being processed", nil)

var errNoReviewConversation = apperr.New(http.StatusBadRequest, apperr.ReviewConversationMissing, "no react conversation", nil)
var ErrReactAlreadyDone = apperr.New(http.StatusBadRequest, apperr.AlreadyDone, "react already done", nil)

const liveScanTimeout = 40 * time.Second

// LiveEnabled reports whether this node supports direct-preview Live editing.
func (e *Engine) LiveEnabled(runID, nodeID string) bool {
	c, err := e.loadCtx(runID)
	if err != nil {
		return false
	}
	n := c.graph.FindNode(nodeID)
	return n != nil && models.LiveVariantsEnabled(n.Caps)
}

func (e *Engine) reviewAgentNode(runID, nodeID string) bool {
	c, err := e.loadCtx(runID)
	if err != nil {
		return false
	}
	n := c.graph.FindNode(nodeID)
	return n != nil && n.Caps.ReviewEnabled()
}

// liveQueueKind preserves the node's normal execution contract: clarify
// Agents use ReactReply (clarification/force-confirm), others use review.
func (e *Engine) liveQueueKind(runID, nodeID string) models.ConversationKind {
	if c, err := e.loadCtx(runID); err == nil {
		if n := c.graph.FindNode(nodeID); n != nil && n.Caps.Clarify() {
			return models.ConversationKindClarify
		}
	}
	return models.ConversationKindReview
}

// LiveSessions lists a node's Live sessions, newest first. openOnly keeps
// sessions that are not accepted, discarded or done.
func (e *Engine) LiveSessions(runID, nodeID string, openOnly bool) []previewapi.Session {
	return e.liveSessions.List(runID, nodeID, openOnly)
}

func (e *Engine) liveSession(runID, nodeID, sid string) (*previewapi.Session, error) {
	return e.liveSessions.Lookup(runID, nodeID, sid)
}

// publishLive tells every run subscriber (and drawers, via the public filter)
// where a session stands.
func (e *Engine) publishLive(sess *previewapi.Session) {
	if sess == nil {
		return
	}
	b, err := json.Marshal(map[string]any{
		"type": "live", "runId": sess.RunID, "nodeId": sess.NodeID, "session": sess,
	})
	if err != nil {
		return
	}
	e.broker.Publish(sess.RunID, b)
}

// reviewConvOpen checks the node has a live (not finished) review dialogue.
func (e *Engine) reviewConvOpen(runID, nodeID string) error {
	var conv models.ReactConversation
	if err := e.db.Where("run_id = ? AND node_id = ?", runID, nodeID).
		Order("iteration desc, id desc").First(&conv).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return errNoReviewConversation
		}
		return err
	}
	if conv.Done {
		return ErrReactAlreadyDone
	}
	return nil
}

// ReactLiveAs handles one Live request from owner: it moves the session's
// state, then queues the request as a review turn for the parked agent. A
// repeated request (double click, refresh) returns the session unchanged.
func (e *Engine) ReactLiveAs(owner, runID, nodeID string, ev models.LiveEvent) (*previewapi.Session, error) {
	return e.ReactLiveWithAttachmentsAs(owner, runID, nodeID, ev, nil, nil)
}

// ReactLiveWithAttachmentsAs preserves attachments and annotations when the
// chat composer sends a Live request instead of an ordinary reply.
func (e *Engine) ReactLiveWithAttachmentsAs(owner, runID, nodeID string, ev models.LiveEvent, images []models.PromptImage, annotations []models.ReactAnnotation) (*previewapi.Session, error) {
	l := e.nodeLanguageOf(runID, nodeID)
	if err := e.prepareLiveRequest(owner, runID, nodeID, l, &ev, len(images) > 0 || len(annotations) > 0); err != nil {
		return nil, err
	}

	e.liveMu.Lock()
	defer e.liveMu.Unlock()

	cur, err := e.liveSession(runID, nodeID, ev.SID)
	if err != nil {
		return nil, err
	}
	if cur == nil && e.liveSessions.Exists(ev.SID) {
		return nil, prompts.NewError(prompts.LiveSidTaken, nil)
	}
	state := models.LiveStateUnset
	if cur != nil {
		state = cur.State
		discarded, err := e.prepareLiveSession(cur, &ev)
		if err != nil {
			return nil, err
		}
		if discarded {
			return cur, nil
		}
	}
	if ev.Op == models.LiveOpMountFailed && ev.Auto && cur != nil && (cur.MountAutoReported || cur.State != models.LiveStateReady) {
		// The page already reported this attempt (or a stale tab saw an old
		// state); the person can still report manually from the page hint.
		return cur, nil
	}
	next, err := models.NextLiveState(state, ev.Op)
	if errors.Is(err, models.ErrLiveDuplicate) {
		return cur, nil
	}
	if err != nil {
		return nil, err
	}
	images, err = blob.IngestPromptImages(context.Background(), e.blobs, images)
	if err != nil {
		return nil, fmt.Errorf("ingest attachments: %w", err)
	}
	if cur == nil && ev.Op != models.LiveOpSteer {
		if err := e.requireLiveSlot(runID, nodeID, ev.Replace); err != nil {
			return nil, err
		}
	}

	sess, prev := liveSessionForEvent(cur, owner, runID, nodeID, l, ev, next)
	if err := e.liveSessions.Save(sess); err != nil {
		return nil, err
	}

	effective := models.RenderLiveEvent(l, ev, sess)
	if block := models.RenderAnnotations(l, annotations); block != "" {
		effective += "\n" + block
	}
	item := &reviewQueueItem{
		ID:          uuid.NewString(),
		Text:        models.LiveEventText(l, ev, sess),
		Effective:   effective,
		Images:      images,
		Annotations: annotations,
		Source:      models.ReviewTurnSourceNode,
		Owner:       owner,
		Live:        models.NewLiveRef(ev, sess.ID),
	}
	if _, err := e.enqueueReviewItem(runID, nodeID, e.liveQueueKind(runID, nodeID), item); err != nil {
		if prev != nil {
			_ = e.liveSessions.Save(prev)
		} else {
			_ = e.liveSessions.Delete(sess.ID)
		}
		return nil, err
	}
	e.publishLive(sess)
	return sess, nil
}

func (e *Engine) requireLiveSlot(runID, nodeID string, replacing bool) error {
	for _, live := range e.LiveSessions(runID, nodeID, true) {
		if live.Mode != models.LiveSessionModeSteer && !(replacing && live.State == models.LiveStateDiscarding) {
			return prompts.NewError(prompts.LiveOpenSession, prompts.Args{"Summary": live.Summary})
		}
	}
	return nil
}

func (e *Engine) prepareLiveRequest(owner, runID, nodeID string, l lang.Tag, ev *models.LiveEvent, hasAttachments bool) error {
	if e.IsHalted() {
		return errServerHalting
	}
	if strings.TrimSpace(string(ev.Op)) == string(models.LiveOpGenerate) && strings.TrimSpace(string(ev.Scope)) == string(models.LiveScopePage) && strings.TrimSpace(ev.Prompt) == "" && hasAttachments {
		ev.Prompt = prompts.Text(l, prompts.LiveAttachmentsDefaultPrompt, nil)
	}
	if err := ev.Normalize(l); err != nil {
		return err
	}
	if !e.LiveEnabled(runID, nodeID) {
		return ErrLiveDisabled
	}
	if err := e.reviewConvOpen(runID, nodeID); err != nil {
		return err
	}
	// A settled clarify visit rejects Live before a request is accepted.
	if e.nodeIsClarify(runID, nodeID) {
		if err := e.errIfClarifyVisitEnded(runID, nodeID, false, nil); err != nil {
			return err
		}
	}
	if ev.Replace {
		return e.discardIdleLiveForReplace(owner, runID, nodeID, ev.SID)
	}
	return nil
}

func (e *Engine) prepareLiveSession(cur *previewapi.Session, ev *models.LiveEvent) (discarded bool, err error) {
	if ev.Op == models.LiveOpSteer && cur.Mode != models.LiveSessionModeSteer {
		return false, prompts.NewError(prompts.LiveSteerReuse, nil)
	}
	if ev.Op == models.LiveOpAccept && cur.State == models.LiveStateFailed {
		if !cur.RetryAccept || ev.Variant != cur.Selected {
			return false, prompts.NewError(prompts.LiveAcceptRetryOnly, nil)
		}
		// A retry uses the durable adoption request and its saved settings.
		ev.Params, ev.Retry = cur.FinalParams, true
	}
	if (ev.Op == models.LiveOpAccept || (ev.Op == models.LiveOpRefine && ev.Count == 0)) && !liveVariantExists(cur, ev.Variant) {
		return false, prompts.NewError(prompts.LiveVariantMissing, nil)
	}
	if ev.Op != models.LiveOpDiscard || cur.Mode != models.LiveSessionModeSteer || cur.State != models.LiveStateFailed {
		return false, nil
	}
	// Dismissing a failed Steer preserves its partial edits.
	cur.State, cur.Error = models.LiveStateDiscarded, ""
	if err := e.liveSessions.Save(cur); err != nil {
		return false, err
	}
	e.publishLive(cur)
	return true, nil
}

func liveSessionForEvent(cur *previewapi.Session, owner, runID, nodeID string, l lang.Tag, ev models.LiveEvent, next models.LiveState) (*previewapi.Session, *previewapi.Session) {
	sess := cur
	var prev *previewapi.Session
	if sess == nil {
		sess = &previewapi.Session{
			ID: ev.SID, RunID: runID, NodeID: nodeID, Owner: owner,
			Action: ev.Action, Prompt: ev.Prompt, Count: ev.Count, URL: ev.URL,
		}
		switch ev.Op {
		case models.LiveOpInsert:
			sess.Mode = models.LiveSessionModeInsert
		case models.LiveOpSteer:
			sess.Mode = models.LiveSessionModeSteer
		default:
			sess.Mode = models.LiveSessionModeReplace
		}
		if ev.Element != nil {
			sess.Selector = ev.Element.Selector
			sess.Summary = models.LiveSummary(l, ev.Element)
		} else if ev.Scope == models.LiveScopePage {
			sess.Summary = prompts.Text(l, prompts.LivePageCandidates, nil)
		}
	} else {
		cp := *cur
		prev = &cp
	}
	sess.State, sess.Error = next, ""
	switch ev.Op {
	case models.LiveOpAccept:
		sess.Selected = ev.Variant
		sess.FinalParams = ev.Params
		sess.RetryAccept = true
	case models.LiveOpSteer:
		sess.Prompt = ev.Prompt
		if ev.URL != "" {
			sess.URL = ev.URL
		}
	case models.LiveOpMountFailed:
		sess.Error = ev.Error
		sess.RetryAccept = false
		if ev.Auto {
			sess.MountAutoReported = true
		}
	case models.LiveOpRefine:
		sess.RetryAccept = false
		sess.MountAutoReported = false
	case models.LiveOpDiscard:
		sess.RetryAccept = false
	case models.LiveOpGenerate, models.LiveOpInsert:
	}
	return sess, prev
}

// ReactReplyLiveCtxWithPermissionAs sends a plain chat message while a Live
// session is open: the prompt tells the agent which variant "this" means. It
// carries the server-derived Live permission through the queue. A react_only comment cannot authorize Live tool writes,
// even when its body includes a forged liveCtx.
func (e *Engine) ReactReplyLiveCtxWithPermissionAs(owner, runID, nodeID, text string, images []models.PromptImage, annotations []models.ReactAnnotation, ctx *models.LiveCtx, allowLive bool) error {
	return e.reactReplyLiveCtx(owner, runID, nodeID, "", text, images, annotations, ctx, allowLive)
}

// ReactReplyLiveCtxWithPermissionIDAs is ReactReplyLiveCtxWithPermissionAs
// carrying the sender's optional clientMessageID with the queued turn.
func (e *Engine) ReactReplyLiveCtxWithPermissionIDAs(owner, runID, nodeID, clientMessageID, text string, images []models.PromptImage, annotations []models.ReactAnnotation, ctx *models.LiveCtx, allowLive bool, refs ...models.MessageReference) error {
	return e.reactReplyLiveCtx(owner, runID, nodeID, clientMessageID, text, images, annotations, ctx, allowLive, refs...)
}

// ReactReplyLiveCtxWithIDAs is ReactReplyLiveCtxWithPermissionAs with Live
// allowed, carrying the sender's optional clientMessageID with the queued turn.
// refs are validated @ references (see services.PrepareScopedReferences).
func (e *Engine) ReactReplyLiveCtxWithIDAs(owner, runID, nodeID, clientMessageID, text string, images []models.PromptImage, annotations []models.ReactAnnotation, ctx *models.LiveCtx, refs ...models.MessageReference) error {
	return e.reactReplyLiveCtx(owner, runID, nodeID, clientMessageID, text, images, annotations, ctx, true, refs...)
}

func (e *Engine) reactReplyLiveCtx(owner, runID, nodeID, clientMessageID, text string, images []models.PromptImage, annotations []models.ReactAnnotation, ctx *models.LiveCtx, allowLive bool, refs ...models.MessageReference) error {
	l := e.nodeLanguageOf(runID, nodeID)
	if e.IsHalted() {
		return errServerHalting
	}
	var sess *previewapi.Session
	var err error
	if ctx != nil && models.ValidLiveSID(ctx.SID) && e.LiveEnabled(runID, nodeID) {
		sess, err = e.liveSession(runID, nodeID, ctx.SID)
		if err != nil {
			return err
		}
		if sess != nil && (!sess.Open() || sess.Mode == models.LiveSessionModeSteer) {
			sess = nil
		}
	}
	if sess == nil && allowLive {
		return e.routeReactReply(owner, runID, nodeID, text, images, annotations, false, false, false, clientMessageID, refs...)
	}
	if strings.TrimSpace(text) == "" && len(images) == 0 && len(annotations) == 0 && len(refs) == 0 {
		return errEmptyReply
	}
	if err := e.reviewConvOpen(runID, nodeID); err != nil {
		return err
	}
	if e.nodeIsClarify(runID, nodeID) {
		dropped := &DroppedTurn{ClientMessageID: clientMessageID, Text: text, Images: images, Annotations: annotations}
		if err := e.errIfClarifyVisitEnded(runID, nodeID, false, dropped); err != nil {
			return err
		}
	}
	images, err = blob.IngestPromptImages(context.Background(), e.blobs, images)
	if err != nil {
		return fmt.Errorf("ingest attachments: %w", err)
	}
	effective := renderReviewHuman(l, text, annotations)
	item := &reviewQueueItem{
		ID: uuid.NewString(), Text: text, Images: images, Annotations: annotations,
		References: refs, ReferenceUser: referencesSender(refs),
		Source: models.ReviewTurnSourceNode, Owner: owner, LiveWritesDenied: !allowLive, ClientMessageID: clientMessageID,
	}
	if sess != nil {
		if !liveVariantExists(sess, ctx.Current) {
			return prompts.NewError(prompts.LiveCurrentVariantMissing, nil)
		}
		params, err := models.NormalizeLiveParams(ctx.Params)
		if err != nil {
			return err
		}
		snapshot := &models.LiveCtx{SID: ctx.SID, Current: ctx.Current, Params: params}
		if allowLive {
			item.LiveChat = snapshot
			item.Live = &models.LiveRef{SID: snapshot.SID, Op: models.LiveOpRefine, Variant: snapshot.Current}
			effective = models.RenderLiveCtx(l, *snapshot, sess) + "\n" + effective
		} else {
			effective = prompts.Text(l, prompts.LiveContextCommentOnly, prompts.Args{"SID": sess.ID, "N": snapshot.Current}) + effective
		}
	}
	item.Effective = effective
	_, err = e.enqueueReviewItem(runID, nodeID, e.liveQueueKind(runID, nodeID), item)
	return err
}

func liveVariantExists(sess *previewapi.Session, n int) bool {
	for _, v := range sess.Variants {
		if v.N == n {
			return true
		}
	}
	return false
}

// activeLiveChat snapshots authorization from the turn currently running, not
// from a later queued message or mutable page state.
func (e *Engine) activeLiveChat(runID, nodeID string) (*models.LiveCtx, bool) {
	s := e.laneSession(runID, nodeID, "")
	if s == nil {
		return nil, false
	}
	active, ok := s.Active()
	if !ok {
		return nil, false
	}
	return active.LiveChat, active.LiveWritesDenied
}

func (e *Engine) failCancelledQueuedLive(runID, nodeID, sid string) {
	l := e.nodeLanguageOf(runID, nodeID)
	e.liveMu.Lock()
	defer e.liveMu.Unlock()
	sess, err := e.liveSession(runID, nodeID, sid)
	if err != nil || sess == nil {
		return
	}
	switch sess.State {
	case models.LiveStateGenerating, models.LiveStateRefining, models.LiveStateAccepting, models.LiveStateDiscarding:
		sess.State = models.LiveStateFailed
		sess.Error = prompts.Text(l, prompts.LiveCancelledBeforeRun, nil)
		if err := e.liveSessions.Save(sess); err != nil {
			log.Warn().Err(err).Str("sid", sid).Msg("cancel queued live session")
			return
		}
		e.publishLive(sess)
	} //exhaustive:ignore A cancelled queue entry can fail only an in-flight phase.
}

// discardIdleLiveForReplace queues a discard for each ready or failed
// candidate set so a replacing page generate can follow it in the same queue.
// If the generate then fails to enqueue, the discards stand and the page
// returns to the original.
func (e *Engine) discardIdleLiveForReplace(owner, runID, nodeID, sid string) error {
	if cur, err := e.liveSession(runID, nodeID, sid); err != nil {
		return err
	} else if cur != nil {
		return nil
	}
	var idle []string
	for _, s := range e.LiveSessions(runID, nodeID, true) {
		if s.Mode == models.LiveSessionModeSteer {
			continue
		}
		switch s.State {
		case models.LiveStateGenerating, models.LiveStateRefining, models.LiveStateAccepting:
			return ErrLiveBusy
		case models.LiveStateReady, models.LiveStateFailed:
			idle = append(idle, s.ID)
		} //exhaustive:ignore Only busy or discardable sessions affect replacement.
	}
	for _, id := range idle {
		if _, err := e.ReactLiveAs(owner, runID, nodeID, models.LiveEvent{Op: models.LiveOpDiscard, SID: id}); err != nil {
			return err
		}
	}
	return nil
}

// DiscardAllLiveAs queues a discard for every open Live session on the node.
func (e *Engine) DiscardAllLiveAs(owner, runID, nodeID string) (int, error) {
	n := 0
	for _, s := range e.LiveSessions(runID, nodeID, true) {
		if s.State == models.LiveStateDiscarding || (s.Mode == models.LiveSessionModeSteer && s.State != models.LiveStateFailed) {
			continue
		}
		if _, err := e.ReactLiveAs(owner, runID, nodeID, models.LiveEvent{Op: models.LiveOpDiscard, SID: s.ID}); err != nil {
			return n, err
		}
		n++
	}
	return n, nil
}

// ApplyLiveReport applies a live_update call from the node's agent
// (implements mcp.LiveUpdater).
func (e *Engine) ApplyLiveReport(runID, nodeID string, u mcp.LiveReport) (*previewapi.Session, error) {
	l := e.nodeLanguageOf(runID, nodeID)
	u.SID = strings.TrimSpace(u.SID)
	u.State = models.LiveState(strings.TrimSpace(string(u.State)))
	if !models.ValidLiveSID(u.SID) {
		return nil, prompts.NewError(prompts.LiveReportSidInvalid, nil)
	}
	chat, denied := e.activeLiveChat(runID, nodeID)
	if denied {
		return nil, prompts.NewError(prompts.LiveReportNotAllowed, nil)
	}
	e.liveMu.Lock()
	defer e.liveMu.Unlock()
	sess, err := e.liveSession(runID, nodeID, u.SID)
	if err != nil {
		return nil, err
	}
	if sess == nil {
		return nil, prompts.NewError(prompts.LiveReportNoSession, prompts.Args{"SID": u.SID})
	}
	repeated, err := validateLiveReportTarget(sess, chat, u)
	if err != nil {
		return nil, err
	}
	if repeated {
		return sess, nil
	}
	if err := models.CheckLiveReport(sess.State, u.State); err != nil {
		return nil, err
	}
	if u.State == models.LiveStateDone && sess.Mode != models.LiveSessionModeSteer {
		return nil, prompts.NewError(prompts.LiveReportCandidatesReady, nil)
	}
	if u.State == models.LiveStateRefining {
		sess.RetryAccept = false
		sess.MountAutoReported = false
		sess.Selected = chat.Current
		if u.Variant > 0 {
			sess.Selected = u.Variant
		}
	}
	if u.State == models.LiveStateAccepting {
		sess.Selected = chat.Current
		sess.FinalParams = chat.Params
		sess.RetryAccept = true
	}
	fromState := sess.State
	if u.Variants != nil {
		vs, err := models.NormalizeLiveVariants(u.Variants)
		if err != nil {
			return nil, err
		}
		sess.Variants = vs
	}
	if f := strings.TrimSpace(u.File); f != "" {
		sess.File = clipString(f, 512)
	}
	sess.State = u.State
	if u.State == models.LiveStateAccepted || u.State == models.LiveStateDiscarded || u.State == models.LiveStateReady {
		sess.RetryAccept = false
	}
	sess.Error = ""
	if u.State == models.LiveStateFailed {
		sess.Error = clipString(strings.TrimSpace(u.Error), 2000)
		if sess.Error == "" {
			sess.Error = prompts.Text(l, prompts.LiveAgentFailed, nil)
		}
	}
	if u.State == models.LiveStateReady {
		if err := liveReadyVariantsError(sess, fromState); err != nil {
			return nil, err
		}
	}
	if err := e.liveSessions.Save(sess); err != nil {
		return nil, err
	}
	e.publishLive(sess)
	return sess, nil
}

func validateLiveReportTarget(sess *previewapi.Session, chat *models.LiveCtx, report mcp.LiveReport) (bool, error) {
	if report.State != models.LiveStateAccepting && report.State != models.LiveStateRefining {
		return false, nil
	}
	if chat == nil || chat.SID != sess.ID || !liveVariantExists(sess, chat.Current) {
		return false, prompts.NewError(prompts.LiveReportNeedsContext, nil)
	}
	target := chat.Current
	if report.Variant != 0 {
		target = report.Variant
	}
	if !liveVariantExists(sess, target) {
		return false, prompts.NewError(prompts.LiveVariantMissing, nil)
	}
	if report.State == models.LiveStateAccepting && target != chat.Current {
		return false, prompts.NewError(prompts.LiveReportSwitchFirst, nil)
	}
	if report.State == models.LiveStateAccepting && sess.State == models.LiveStateAccepting {
		if sess.Selected != chat.Current {
			return false, prompts.NewError(prompts.LiveReportOtherAccepting, nil)
		}
		return true, nil // A repeated begin keeps the frozen settings.
	}
	return false, nil
}

// liveReadyVariantsError also guards recovery after a turn without live_update.
// Count is the initial generation request; refine(count) means additional
// variants, so an existing session's refined list may exceed that initial count.
func liveReadyVariantsError(sess *previewapi.Session, fromState models.LiveState) error {
	if sess.Mode == models.LiveSessionModeSteer {
		return nil
	}
	if len(sess.Variants) == 0 {
		return prompts.NewError(prompts.LiveReadyNeedsVariants, nil)
	}
	if sess.Mode != models.LiveSessionModeReplace || sess.Selector != "" {
		return nil
	}
	if fromState == models.LiveStateFailed {
		return prompts.NewError(prompts.LiveCandidatesFailed, nil)
	}
	if fromState == models.LiveStateGenerating {
		count := sess.Count
		if count == 0 {
			count = 3 // same default as LiveEvent.Normalize
		}
		if count < models.LiveMinVariants || count > models.LiveMaxVariants {
			return prompts.NewError(prompts.LiveCandidatesCountInvalid, nil)
		}
		if len(sess.Variants) != count {
			return prompts.NewError(prompts.LiveCandidatesCountMismatch, prompts.Args{"Want": count, "Got": len(sess.Variants)})
		}
	} else if len(sess.Variants) < models.LiveMinVariants {
		return prompts.NewError(prompts.LiveCandidatesTooFew, nil)
	}
	return nil
}

// settleLiveAfterTurn resolves a session the agent left mid-transition (it
// never called live_update) by looking at the markers in source.
func (e *Engine) settleLiveAfterTurn(runID, nodeID, sid string, interrupted bool) {
	pendingState := func() *previewapi.Session {
		sess, err := e.liveSession(runID, nodeID, sid)
		if err != nil || sess == nil {
			return nil
		}
		switch sess.State {
		case models.LiveStateGenerating, models.LiveStateRefining, models.LiveStateAccepting, models.LiveStateDiscarding:
			return sess
		} //exhaustive:ignore Only an in-flight session participates in turn settlement.
		return nil
	}
	e.liveMu.Lock()
	before := pendingState()
	e.liveMu.Unlock()
	if before == nil {
		return
	}
	// Scan without the lock: it is a sandbox round trip.
	present, scanned := e.liveMarkerPresent(runID, nodeID, sid)

	e.liveMu.Lock()
	defer e.liveMu.Unlock()
	sess := pendingState()
	if sess == nil || sess.State != before.State || !sess.UpdatedAt.Equal(before.UpdatedAt) {
		return // moved on (a live_update or a new request) while we scanned
	}
	next, msg := settleLiveState(e.nodeLanguageOf(runID, nodeID), sess, present, scanned, interrupted)
	sess.State = next
	sess.Error = msg
	if !models.LiveStateOpen(next) {
		sess.RetryAccept = false
	}
	logDBError(e.liveSessions.Save(sess), runID, "settle live session")
	e.publishLive(sess)
}

// settleLiveState is the pure decision behind settleLiveAfterTurn.
func settleLiveState(l lang.Tag, sess *previewapi.Session, present, scanned, interrupted bool) (models.LiveState, string) {
	if sess.Mode == models.LiveSessionModeSteer && interrupted {
		return models.LiveStateFailed, prompts.Text(l, prompts.LiveSteerInterrupted, nil)
	}
	if !scanned {
		return models.LiveStateFailed, prompts.Text(l, prompts.LiveNoReportNoScan, nil)
	}
	switch sess.State {
	case models.LiveStateGenerating, models.LiveStateRefining:
		if sess.Mode == models.LiveSessionModeSteer {
			return models.LiveStateDone, ""
		}
		if present && !interrupted && len(sess.Variants) > 0 {
			if err := liveReadyVariantsError(sess, sess.State); err != nil {
				return models.LiveStateFailed, prompts.Message(l, err)
			}
			return models.LiveStateReady, ""
		}
		if present {
			return models.LiveStateFailed, prompts.Text(l, prompts.LiveNoVariantList, nil)
		}
		if interrupted {
			return models.LiveStateFailed, prompts.Text(l, prompts.LiveInterruptedNoVariants, nil)
		}
		return models.LiveStateFailed, prompts.Text(l, prompts.LiveNoVariantsWritten, nil)
	case models.LiveStateAccepting:
		if interrupted {
			return models.LiveStateFailed, prompts.Text(l, prompts.LiveAcceptInterrupted, nil)
		}
		if present {
			return models.LiveStateFailed, prompts.Text(l, prompts.LiveMarkersAfterAccept, nil)
		}
		return models.LiveStateAccepted, ""
	default: // discarding
		if present {
			return models.LiveStateFailed, prompts.Text(l, prompts.LiveMarkersAfterDiscard, nil)
		}
		return models.LiveStateDiscarded, ""
	}
}

// liveMarkerPresent scans the parked worktree; scanned=false when it could not.
func (e *Engine) liveMarkerPresent(runID, nodeID, sid string) (present, scanned bool) {
	sc, ok := e.provider.(runtime.LiveMarkerScanner)
	if !ok {
		return false, false
	}
	ctx, cancel := context.WithTimeout(context.Background(), liveScanTimeout)
	defer cancel()
	sids, parked, err := sc.LiveMarkerSIDs(ctx, runID, nodeID)
	if err != nil || !parked {
		return false, false
	}
	for _, s := range sids {
		if s == sid {
			return true, true
		}
	}
	return false, true
}

// Prepare only when this queued generation actually starts: preceding ordinary
// turns may still be cloning the repository. Never initialize during accept or
// confirm, when a leftover marker must not become a new baseline. l is the
// node's language, for the guard's message to its Agent.
func (e *Engine) prepareLiveTurn(ctx context.Context, l lang.Tag, runID, nodeID string, item *reviewQueueItem) error {
	if item.Live == nil || (item.Live.Op != models.LiveOpGenerate && item.Live.Op != models.LiveOpInsert && item.Live.Op != models.LiveOpSteer) {
		return nil
	}
	ctx, cancel := context.WithTimeout(ctx, liveScanTimeout)
	defer cancel()
	if prep, ok := e.provider.(runtime.LiveBaselinePreparer); ok {
		if err := prep.PrepareLiveBaseline(ctx, runID, nodeID); err != nil {
			return err
		}
	}
	if sc, ok := e.provider.(runtime.LiveMarkerScanner); ok {
		sc.InstallLiveGuard(ctx, runID, nodeID, l)
	}
	return nil
}

// checkLiveClosed is the confirm gate: no open session, no marker in source.
// Scan errors and a missing scanner fail closed while Live is enabled.
func (e *Engine) checkLiveClosed(runID, nodeID string) error {
	if !e.LiveEnabled(runID, nodeID) {
		return nil
	}
	if len(e.LiveSessions(runID, nodeID, true)) > 0 {
		return ErrLiveOpen
	}
	// A clarify or review dialogue may register a preview without ever
	// editing source, so it does not depend on a live sandbox merely because
	// it can preview. Once Live has been used, the fail-closed scan applies,
	// including terminal sessions.
	if e.liveQueueKind(runID, nodeID) == models.ConversationKindClarify || e.reviewAgentNode(runID, nodeID) {
		count, err := e.liveSessions.Count(runID, nodeID)
		if err != nil {
			return ErrLiveScanFailed
		}
		if count == 0 {
			return nil
		}
	}
	sc, ok := e.provider.(runtime.LiveMarkerScanner)
	if !ok {
		return ErrLiveScanFailed
	}
	ctx, cancel := context.WithTimeout(context.Background(), liveScanTimeout)
	defer cancel()
	sids, parked, err := sc.LiveMarkerSIDs(ctx, runID, nodeID)
	if err != nil || !parked {
		return ErrLiveScanFailed
	}
	if len(sids) > 0 {
		return ErrLiveOpen
	}
	return nil
}

func clipString(s string, max int) string {
	r := []rune(s)
	if len(r) <= max {
		return s
	}
	return string(r[:max])
}
