package engine

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/cocofhu/grasp/internal/apperr"
	"github.com/cocofhu/grasp/internal/blob"
	"github.com/cocofhu/grasp/internal/chatcmd"
	"github.com/cocofhu/grasp/internal/chatsession"
	"github.com/cocofhu/grasp/internal/lang"
	"github.com/cocofhu/grasp/internal/models"
	"github.com/cocofhu/grasp/internal/prompts"
	"github.com/cocofhu/grasp/internal/run/visitselection"
	"github.com/cocofhu/grasp/internal/runtime"

	"github.com/google/uuid"
	"github.com/rs/zerolog/log"
)

// MaxReviewQueueItems caps pending (not-yet-started) review/clarify turns per
// parked producer session. The platform FIFO is authoritative for UI waiting.
// Review Cancel clears this queue; clarify Cancel keeps it and pumps the next item.
const MaxReviewQueueItems = chatsession.DefaultCapacity

var errReviewSessionMissing = apperr.New(http.StatusBadRequest, apperr.ReviewSessionUnavailable, "no session", nil)

// reviewQueueItem is one not-yet-started (or active) turn on a producer
// session. Source distinguishes node-inline review vs gate hot-revise for
// turn_begin/gate BodyMd refresh; both share the same FIFO.
type reviewQueueItem struct {
	ID          string
	Text        string // raw human text (persisted on turn_begin)
	Effective   string // annotations folded (sent to agent)
	Images      []models.PromptImage
	Annotations []models.ReactAnnotation
	Command     chatcmd.Command `json:",omitzero"`
	// References are the validated @ picks; pinned when the turn begins.
	References []models.MessageReference
	// ReferenceUser is the sender References were validated for. Never
	// exposed in frames.
	ReferenceUser string
	Source        models.ReviewTurnSource
	GateNodeID    string
	Force         bool // clarify force wrap-up (rare via enqueue; normally sync)
	// RetryLast re-runs the last human without inserting another human row
	// (cover-this-turn after empty/failed agent).
	RetryLast bool
	// Owner is who sent the turn (pagebridge owner id). Page tools act only on
	// this person's page. Never exposed in frames.
	Owner string
	// PageSession is the page_* session id minted while this turn runs, and
	// only when the sender is on the direct preview with page control open.
	// Sent only in the agent prompt; never persisted or exposed in frames.
	PageSession string `json:"-"`
	// Live marks a Live variant request; persisted on the human message.
	Live *models.LiveRef
	// LiveChat snapshots the variant and knobs when the human sends a plain
	// message. Only this active turn may begin implicit refinement/adoption.
	LiveChat *models.LiveCtx
	// LiveTurn preserves whether the prompt carries an operable Live context.
	// Older queued items lack it and use the runtime's legacy prompt check.
	LiveTurn *bool `json:",omitempty"`
	// LiveWritesDenied is server-derived share permission, never client input.
	LiveWritesDenied bool
	// Preview shares authorize a particular visit, even while a turn waits.
	PreviewIteration int
	// AutoRetryOnResume marks the system first-message turn that ResumeFrom
	// will redeliver. Surfaced on ClarifyVisitEndedError for the frontend.
	AutoRetryOnResume bool
	// ClientMessageID is the sender's optional message id (never shown to the
	// agent); echoed on a visit-ended drop frame.
	ClientMessageID string
}

// joinsRunningTurn reports whether the item is plain input a running turn can
// take as is. Commands, references, picks, retries and Live requests are
// prepared and recorded per turn, so they run as a turn of their own; so does
// input from a sender without Live write access, which a running turn would
// otherwise carry out with its own.
func (it *reviewQueueItem) joinsRunningTurn() bool {
	return it.Command.Name == "" && len(it.References) == 0 && len(it.Annotations) == 0 &&
		!it.RetryLast && !it.Force && it.Live == nil && it.LiveChat == nil && it.PreviewIteration == 0 && !it.AutoRetryOnResume &&
		!it.LiveWritesDenied
}

func reviewItemView(it *reviewQueueItem) chatsession.ItemView {
	return chatsession.ItemView{ID: it.ID, ClientMessageID: it.ClientMessageID, Text: it.Text, Images: it.Images, Annotations: it.Annotations, References: it.References}
}

// referencesSender is the user the references were validated for; every
// reference of one turn shares it.
func referencesSender(refs []models.MessageReference) string {
	for _, r := range refs {
		if r.UserID != "" {
			return r.UserID
		}
	}
	return ""
}

// pinTurnReferences fixes the turn's reference snapshots now that it begins
// and returns the agent prompt with the reference block in front, where
// annotations go.
func (e *Engine) pinTurnReferences(l lang.Tag, runID, nodeID string, item *reviewQueueItem) string {
	if len(item.References) == 0 || e.refs == nil {
		return item.Effective
	}
	item.References = e.refs.PinRunReferences(runID, nodeID, item.ReferenceUser, item.References)
	return withReferenceBlock(e.refs.RenderReferenceBlock(l, item.References), item.Effective)
}

// pinSyncReferences is pinTurnReferences for the synchronous confirm path,
// which runs its turn without a queue item.
func (e *Engine) pinSyncReferences(l lang.Tag, runID, nodeID string, refs []models.MessageReference, prompt string) ([]models.MessageReference, string) {
	item := &reviewQueueItem{References: refs, ReferenceUser: referencesSender(refs), Effective: prompt}
	prompt = e.pinTurnReferences(l, runID, nodeID, item)
	return item.References, prompt
}

// renderedReferences re-renders the block of references pinned earlier (a
// retried turn keeps its original snapshot).
func (e *Engine) renderedReferences(l lang.Tag, refs []models.MessageReference, prompt string) string {
	if len(refs) == 0 || e.refs == nil {
		return prompt
	}
	return withReferenceBlock(e.refs.RenderReferenceBlock(l, refs), prompt)
}

func withReferenceBlock(block, prompt string) string {
	switch {
	case block == "":
		return prompt
	case strings.TrimSpace(prompt) == "":
		return block
	default:
		return block + "\n\n" + prompt
	}
}

// reviewSession is one parked producer ACP session on the shared chatsession
// FIFO. Used by review, clarify and share-link visitor lanes.
type reviewSession struct {
	*chatsession.Session[*reviewQueueItem]
	runID      string
	producerID string
	kind       models.ConversationKind
	// lane is "" for the node's own dialogue; a share-link visitor lane runs
	// its own FIFO against a separate sandbox chat (see visitor_lane.go).
	lane   string
	linkID string
}

func (e *Engine) reviewSessionKey(runID, producerID string) string {
	return runID + "|" + producerID
}

func (e *Engine) laneSessionKey(runID, producerID, lane string) string {
	if lane == "" {
		return e.reviewSessionKey(runID, producerID)
	}
	return runID + "|" + producerID + "|" + lane
}

var (
	errReviewProducerMissing = apperr.New(http.StatusConflict, apperr.ReviewProducerMissing, "the upstream producer node does not exist", nil)
	errRetryNothing          = apperr.New(http.StatusConflict, apperr.RetryNothing, "there is no earlier user message to retry", nil)
	errChoiceSubmitted       = apperr.New(http.StatusConflict, apperr.ChoiceAlreadySubmitted, "the choices for this turn are already submitted", nil)
	errReviewQueueFull       = apperr.New(http.StatusConflict, apperr.ReviewQueueFull, "the review queue is full; wait a moment", nil)
	errClarifyQueueFull      = apperr.New(http.StatusConflict, apperr.ClarifyQueueFull, "the clarification queue is full; wait a moment", nil)
)

func (e *Engine) newReviewSession(runID, producerID, lane, linkID string, kind models.ConversationKind) *reviewSession {
	s := &reviewSession{runID: runID, producerID: producerID, kind: kind, lane: lane, linkID: linkID}
	full := errReviewQueueFull
	if kind == models.ConversationKindClarify {
		full = errClarifyQueueFull
	}
	var persist func(*reviewQueueItem, bool, []*reviewQueueItem)
	if lane == "" {
		persist = chatsession.Persister(e.pendingTurns, pendingSurface(kind), e.reviewSessionKey(runID, producerID),
			func(it *reviewQueueItem) string { return it.ID })
	}
	s.Session = chatsession.New(chatsession.Config[*reviewQueueItem]{
		Capacity:   MaxReviewQueueItems,
		Full:       full,
		Language:   e.nodeLanguageOf(runID, producerID),
		View:       reviewItemView,
		Persist:    persist,
		FrameExtra: map[string]any{"kind": string(kind)},
		Publish: func(event string, payload map[string]any) {
			e.publishReviewLane(runID, producerID, lane, event, payload)
		},
		TurnBeginExtra: func(it *reviewQueueItem) map[string]any {
			return map[string]any{"gateNodeId": it.GateNodeID, "source": string(it.Source)}
		},
		BeforeTurn: func(it *reviewQueueItem, done <-chan struct{}) {
			if !it.Command.ChangesContext() && e.pageControlOnline(s.runID, s.producerID, it.Owner) {
				it.PageSession = e.mintPageSession(s, it.Owner, done)
			}
		},
		AfterTurn: func(it *reviewQueueItem) { e.revokePageSession(it.PageSession) },
		Execute: func(ctx context.Context, it *reviewQueueItem) (bool, error) {
			switch {
			case lane != "":
				return e.executeVisitorTurn(ctx, s, it)
			case kind == models.ConversationKindClarify:
				return e.executeClarifyTurn(ctx, s, it)
			default:
				return e.executeReviewTurn(ctx, s, it)
			}
		},
		OnDropped: func(items []*reviewQueueItem) {
			for _, it := range items {
				if it.Live != nil {
					e.failCancelledQueuedLive(runID, producerID, it.Live.SID)
				}
			}
		},
		ErrorExtra: func(err error) map[string]any {
			var ve *ClarifyVisitEndedError
			if errors.As(err, &ve) {
				return ve.FrameExtra(false)
			}
			return nil
		},
		CancelTurn: func() { e.cancelLaneProviderTurn(runID, producerID, lane) },
		SteerTurn: func(ctx context.Context, _, it *reviewQueueItem) chatsession.SteerResult {
			sp, ok := e.provider.(runtime.SessionTurnSteerer)
			if !ok || !it.joinsRunningTurn() {
				return chatsession.SteerRejected
			}
			return runtime.SteerResult(sp.SteerSessionTurn(ctx, runID, producerID, lane, it.Text, it.Images))
		},
		OnIdle: func() { e.dropLaneSessionIfIdle(runID, producerID, lane) },
	})
	return s
}

func (e *Engine) laneSession(runID, producerID, lane string) *reviewSession {
	s, _ := e.reviewSess.Get(e.laneSessionKey(runID, producerID, lane))
	return s
}

func (e *Engine) dropLaneSessionIfIdle(runID, producerID, lane string) {
	e.reviewSess.DropIfIdle(e.laneSessionKey(runID, producerID, lane))
}

// HasLiveReviewSession reports whether a parked ACP review session is still alive
// (hot ReAct). Distinct from ReviewSessionReady, which is true both when idle-hot
// and when no session exists (cold).
func (e *Engine) HasLiveReviewSession(runID, nodeID string) bool {
	rp, ok := e.provider.(runtime.ReviewProvider)
	if !ok {
		return false
	}
	return rp.HasLiveSession(runID, nodeID)
}

// ReviewSessionReady reports whether the producer session has no in-flight turn
// and an empty pending queue (FR4 ready gate for force confirm).
func (e *Engine) ReviewSessionReady(runID, producerID string) bool {
	s := e.laneSession(runID, producerID, "")
	return s == nil || s.Ready()
}

// ReviewSessionState returns waiting count and whether a turn is in flight.
func (e *Engine) ReviewSessionState(runID, producerID string) (waiting int, thinking bool) {
	snap, ok := e.ReviewSessionSnapshotFor(runID, producerID)
	if !ok {
		return 0, false
	}
	return snap.Waiting, snap.Busy
}

// ReviewSessionSnapshotFor returns the leak-safe queue snapshot for one parked session.
func (e *Engine) ReviewSessionSnapshotFor(runID, producerID string) (ReviewSessionSnapshot, bool) {
	return e.laneSnapshot(e.laneSession(runID, producerID, ""))
}

func (e *Engine) laneSnapshot(s *reviewSession) (ReviewSessionSnapshot, bool) {
	if s == nil {
		return ReviewSessionSnapshot{}, false
	}
	sn := s.Snapshot()
	return ReviewSessionSnapshot{
		SessionGeneration: sn.SessionGeneration,
		Revision:          sn.Revision,
		NodeID:            s.producerID,
		Kind:              string(s.kind),
		Waiting:           sn.Waiting,
		Busy:              sn.Busy,
		Items:             sn.Items,
		ActiveItem:        sn.ActiveItem,
	}, true
}

// ReviewSessionSnapshot is the refresh-resume DTO for one parked session.
// Sandbox* mirrors attachSandboxState on the live queue_state frame so a
// refresh and the open page share one orphan-banner fact. SandboxKnown is
// false when the bridge has no view; the DTO then omits the sandbox fields.
type ReviewSessionSnapshot struct {
	SessionGeneration uint64           `json:"sessionGeneration"`
	Revision          uint64           `json:"revision"`
	NodeID            string           `json:"nodeId"`
	Kind              string           `json:"kind"`
	Waiting           int              `json:"waiting"`
	Busy              bool             `json:"busy"`
	Items             []map[string]any `json:"items"`
	ActiveItem        map[string]any   `json:"activeItem,omitempty"`
	SandboxKnown      bool             `json:"-"`
	SandboxBusy       bool             `json:"sandboxBusy"`
	SandboxDesynced   bool             `json:"sandboxDesynced"`
	SandboxSteerable  bool             `json:"sandboxSteerable"`
	// SandboxSteerPending: the platform runs a turn whose sandbox session has
	// not connected yet (steer capability unknown). Only set when !SandboxKnown.
	SandboxSteerPending bool   `json:"sandboxSteerPending,omitempty"`
	SandboxWaiting      int    `json:"sandboxWaiting,omitempty"`
	SandboxRunningOpID  string `json:"sandboxRunningOpId,omitempty"`
}

// ReviewSessionsForRun returns authoritative busy/queue snapshots for refresh resume.
func (e *Engine) ReviewSessionsForRun(runID string) []ReviewSessionSnapshot {
	var sessions []*reviewSession
	e.reviewSess.Range(func(_ string, s *reviewSession) bool {
		if s != nil && s.runID == runID && s.lane == "" {
			sessions = append(sessions, s)
		}
		return true
	})
	out := make([]ReviewSessionSnapshot, 0, len(sessions))
	for _, s := range sessions {
		snap, _ := e.laneSnapshot(s)
		out = append(out, e.decorateSessionSnapshot(s.runID, snap))
	}
	return out
}

// decorateSessionSnapshot copies the same bridge view attachSandboxState puts
// on a live queue_state frame. Platform-idle echoes of a completed turn are
// cleared the same way, so refresh does not disagree with the open page.
func (e *Engine) decorateSessionSnapshot(runID string, snap ReviewSessionSnapshot) ReviewSessionSnapshot {
	payload := map[string]any{
		"waiting": snap.Waiting,
		"busy":    snap.Busy,
	}
	if snap.ActiveItem != nil {
		payload["activeItem"] = snap.ActiveItem
	}
	e.attachSandboxState(runID, snap.NodeID, payload)
	if _, ok := payload["sandboxBusy"]; !ok {
		snap.SandboxSteerPending, _ = payload["sandboxSteerPending"].(bool)
		return snap
	}
	snap.SandboxKnown = true
	if busy, ok := payload["sandboxBusy"].(bool); ok {
		snap.SandboxBusy = busy
	}
	if des, ok := payload["sandboxDesynced"].(bool); ok {
		snap.SandboxDesynced = des
	}
	if steerable, ok := payload["sandboxSteerable"].(bool); ok {
		snap.SandboxSteerable = steerable
	}
	switch w := payload["sandboxWaiting"].(type) {
	case int:
		snap.SandboxWaiting = w
	case int64:
		snap.SandboxWaiting = int(w)
	}
	if id, ok := payload["sandboxRunningOpId"].(string); ok {
		snap.SandboxRunningOpID = id
	}
	return snap
}

// SendReviewSessions replays heads only to the newly subscribed connection.
// Another viewer's delayed reconnect head must never enter the live broker.
func (e *Engine) SendReviewSessions(runID string, write func([]byte) error) error {
	for _, snap := range e.ReviewSessionsForRun(runID) {
		payload := map[string]any{
			"type": "review", "event": "queue_state", "runId": runID, "nodeId": snap.NodeID,
			"sessionGeneration": snap.SessionGeneration,
			"revision":          snap.Revision,
			"waiting":           snap.Waiting,
			"items":             snap.Items,
			"busy":              snap.Busy,
			"kind":              snap.Kind,
		}
		if snap.ActiveItem != nil {
			payload["activeItem"] = snap.ActiveItem
		}
		if snap.SandboxKnown {
			payload["sandboxBusy"] = snap.SandboxBusy
			payload["sandboxDesynced"] = snap.SandboxDesynced
			payload["sandboxSteerable"] = snap.SandboxSteerable
			payload["sandboxWaiting"] = snap.SandboxWaiting
			if snap.SandboxRunningOpID != "" {
				payload["sandboxRunningOpId"] = snap.SandboxRunningOpID
			}
		} else if snap.SandboxSteerPending {
			payload["sandboxSteerPending"] = true
		}
		msg, err := json.Marshal(payload)
		if err != nil {
			return err
		}
		if err := write(msg); err != nil {
			return err
		}
	}
	return nil
}

// EnqueueReviewTurnAs queues a revise turn sent by owner (a pagebridge owner
// id) for the parked producer session and returns immediately with the new
// waiting count. Serial pump starts if idle. Both ReactReply(force=false) and
// GateReactRevise share this entry (FR5).
func (e *Engine) EnqueueReviewTurnAs(owner, runID, producerID, text string, images []models.PromptImage, annotations []models.ReactAnnotation, source, gateNodeID string) (waiting int, err error) {
	return e.enqueueReactTurn(runID, producerID, text, images, annotations, source, gateNodeID, models.ConversationKindReview, false, owner, false, "")
}

// EnqueuePreviewShareTurn adds a guest turn to the existing
// conversation and binds it to the workflow visit the owner shared.
func (e *Engine) EnqueuePreviewShareTurn(owner, runID, nodeID, text string, images []models.PromptImage, annotations []models.ReactAnnotation, refs []models.MessageReference, iteration int) error {
	kind := models.ConversationKindReview
	if e.nodeIsClarify(runID, nodeID) {
		kind = models.ConversationKindClarify
	}
	images, err := blob.IngestPromptImages(context.Background(), e.blobs, images)
	if err != nil {
		return err
	}
	_, err = e.enqueueReviewItem(runID, nodeID, kind, &reviewQueueItem{
		ID: uuid.NewString(), Text: text, Effective: renderReviewHuman(e.nodeLanguageOf(runID, nodeID), text, annotations),
		Images: images, Annotations: annotations, References: refs, Source: models.ReviewTurnSourceNode, Owner: owner,
		PreviewIteration: iteration, LiveWritesDenied: true,
	})
	return err
}

// EnqueueClarifyTurnAs queues a classic react (需求澄清) turn sent by owner (a
// pagebridge owner id) onto the same platform FIFO / WS frame protocol as
// review, returning immediately.
func (e *Engine) EnqueueClarifyTurnAs(owner, runID, nodeID, text string, images []models.PromptImage, annotations []models.ReactAnnotation) (waiting int, err error) {
	return e.EnqueueClarifyTurnWithIDAs(owner, runID, nodeID, "", text, images, annotations)
}

// EnqueueClarifyTurnWithIDAs is EnqueueClarifyTurnAs carrying the sender's
// optional clientMessageID with the queued turn.
func (e *Engine) EnqueueClarifyTurnWithIDAs(owner, runID, nodeID, clientMessageID, text string, images []models.PromptImage, annotations []models.ReactAnnotation, refs ...models.MessageReference) (waiting int, err error) {
	return e.enqueueReactTurn(runID, nodeID, text, images, annotations, "node", "", models.ConversationKindClarify, false, owner, false, clientMessageID, refs...)
}

// EnqueueClarifyFirstMessageAs queues Run.FirstMessage for a clarify visit.
// AutoRetryOnResume is true so a visit-ended refusal tells the client resume
// will redeliver this turn (see fireClarifyFirstMessage).
func (e *Engine) EnqueueClarifyFirstMessageAs(owner, runID, nodeID, text string, images []models.PromptImage, refs ...models.MessageReference) (waiting int, err error) {
	var conv models.ReactConversation
	if err := e.db.Where("run_id = ? AND node_id = ?", runID, nodeID).
		Order("iteration desc, id desc").First(&conv).Error; err != nil {
		return 0, errNoReviewConversation
	}
	if conv.Done {
		return 0, ErrReactAlreadyDone
	}
	return e.enqueueReactTurn(runID, nodeID, text, images, nil, "node", "", models.ConversationKindClarify, false, owner, true, "", refs...)
}

// EnqueueClarifyRetryLast re-runs the latest human turn without inserting a new
// human row. Last agent must be empty/failed (or absent after a lone human).
func (e *Engine) EnqueueClarifyRetryLast(runID, nodeID string) (waiting int, err error) {
	return e.enqueueClarifyRetryLast("", runID, nodeID)
}

func (e *Engine) enqueueClarifyRetryLast(owner, runID, nodeID string) (waiting int, err error) {
	var conv models.ReactConversation
	if err := e.db.Where("run_id = ? AND node_id = ?", runID, nodeID).
		Order("iteration desc, id desc").First(&conv).Error; err != nil {
		return 0, errNoReviewConversation
	}
	if conv.Done {
		return 0, ErrReactAlreadyDone
	}
	// Live display text is not the original authorized event/parameter
	// snapshot. Replaying it as ordinary chat would lose the state transition.
	if lastHumanMessage(conv.Messages).Live != nil {
		return 0, apperr.New(http.StatusConflict, apperr.LiveRetryUnsupported, "retry or discard this variant request from its Live card", nil)
	}
	text, images, annotations, ok := lastRetryableHuman(conv.Messages)
	if !ok {
		return 0, errRetryNothing
	}
	return e.enqueueReactTurn(runID, nodeID, text, images, annotations, "node", "", models.ConversationKindClarify, true, owner, false, "")
}

// lastRetryableHuman finds the latest human whose following agent (if any) is
// empty/failed — suitable for cover-this-turn retry. Pops trailing empty agent
// is done in executeClarifyTurn(RetryLast).
func lastRetryableHuman(msgs []models.ReactMessage) (text string, images []models.PromptImage, anns []models.ReactAnnotation, ok bool) {
	if len(msgs) == 0 {
		return "", nil, nil, false
	}
	last := msgs[len(msgs)-1]
	switch last.Role {
	case models.ReactMessageRoleHuman:
		return last.Text, last.Images, last.Annotations, true
	case models.ReactMessageRoleAgent:
		if !models.RetryableReply(last) {
			return "", nil, nil, false
		}
		if len(msgs) < 2 {
			return "", nil, nil, false
		}
		h := msgs[len(msgs)-2]
		if h.Role != models.ReactMessageRoleHuman {
			return "", nil, nil, false
		}
		return h.Text, h.Images, h.Annotations, true
	default:
		return "", nil, nil, false
	}
}

// lastHumanMessage returns the most recent human turn. Zero value when the
// dialogue holds none.
func lastHumanMessage(msgs []models.ReactMessage) models.ReactMessage {
	for i := len(msgs) - 1; i >= 0; i-- {
		if msgs[i].Role == models.ReactMessageRoleHuman {
			return msgs[i]
		}
	}
	return models.ReactMessage{}
}

func (e *Engine) enqueueReactTurn(runID, producerID, text string, images []models.PromptImage, annotations []models.ReactAnnotation, source, gateNodeID string, kind models.ConversationKind, retryLast bool, owner string, autoRetryOnResume bool, clientMessageID string, refs ...models.MessageReference) (waiting int, err error) {
	if e.IsHalted() {
		return 0, errServerHalting
	}
	if !retryLast && strings.TrimSpace(text) == "" && len(images) == 0 && len(annotations) == 0 && len(refs) == 0 {
		return 0, errEmptyReply
	}
	if kind == models.ConversationKindClarify {
		// Best-effort early refusal. A Cancel landing after this check is
		// caught again when the turn starts (executeClarifyTurn), which sends
		// the same contract as a WS error frame.
		dropped := &DroppedTurn{ClientMessageID: clientMessageID, Text: text, Images: images, Annotations: annotations}
		if err := e.errIfClarifyVisitEnded(runID, producerID, autoRetryOnResume, dropped); err != nil {
			return 0, err
		}
	}
	images, err = blob.IngestPromptImages(context.Background(), e.blobs, images)
	if err != nil {
		return 0, fmt.Errorf("ingest attachments: %w", err)
	}
	item := &reviewQueueItem{
		ID:                uuid.NewString(),
		Text:              text,
		Effective:         renderReviewHuman(e.nodeLanguageOf(runID, producerID), text, annotations),
		Images:            images,
		Annotations:       annotations,
		References:        refs,
		ReferenceUser:     referencesSender(refs),
		Source:            models.ReviewTurnSource(source),
		GateNodeID:        gateNodeID,
		RetryLast:         retryLast,
		Owner:             owner,
		AutoRetryOnResume: autoRetryOnResume,
		ClientMessageID:   clientMessageID,
	}
	return e.enqueueReviewItem(runID, producerID, kind, item)
}

// enqueueReviewItem appends a built turn to the producer session FIFO and
// starts the pump. Attachments must already be ingested.
func (e *Engine) enqueueReviewItem(runID, producerID string, kind models.ConversationKind, item *reviewQueueItem) (waiting int, err error) {
	return e.enqueueLaneItem(runID, producerID, "", "", kind, item)
}

func (e *Engine) enqueueLaneItem(runID, producerID, lane, linkID string, kind models.ConversationKind, item *reviewQueueItem) (waiting int, err error) {
	if e.IsHalted() {
		return 0, errServerHalting
	}
	item.Command = chatcmd.Parse(item.Text)
	item.LiveTurn = new(item.Live != nil && !item.LiveWritesDenied)
	if item.Command.ChangesContext() && lane == "" && item.LiveWritesDenied {
		return 0, chatcmd.ErrSharedContext
	}
	if err := item.Command.Validate(len(item.Images)+len(item.Annotations)+len(item.References) > 0); err != nil {
		return 0, err
	}
	if item.Command.Name == chatcmd.Skill {
		item.Effective = renderReviewHuman(e.nodeLanguageOf(runID, producerID), item.Command.Prompt, item.Annotations)
		item.LiveTurn = new(false)
	}
	s, release := e.reviewSess.AcquireOrCreate(e.laneSessionKey(runID, producerID, lane), func() *reviewSession {
		return e.newReviewSession(runID, producerID, lane, linkID, kind)
	})
	defer release()
	retryLast, text := item.RetryLast, item.Text
	choiceDup := models.IsChoiceReply(text)
	if lane == "" && !retryLast && choiceDup && e.transcriptHasChoiceAfterLatestAsk(runID, producerID) {
		return 0, errChoiceSubmitted
	}
	return s.Enqueue(item, func(active *reviewQueueItem, hasActive bool, pending []*reviewQueueItem) error {
		if !retryLast && choiceDup && hasChoice(active, hasActive, pending) {
			return errChoiceSubmitted
		}
		return nil
	})
}

func hasChoice(active *reviewQueueItem, hasActive bool, pending []*reviewQueueItem) bool {
	if hasActive && models.IsChoiceReply(active.Text) {
		return true
	}
	for _, it := range pending {
		if models.IsChoiceReply(it.Text) {
			return true
		}
	}
	return false
}

// transcriptHasChoiceAfterLatestAsk reports whether the persisted dialogue
// already has a choice-summary human after the newest ask_question turn.
func (e *Engine) transcriptHasChoiceAfterLatestAsk(runID, nodeID string) bool {
	var conv models.ReactConversation
	if err := e.db.Where("run_id = ? AND node_id = ?", runID, nodeID).
		Order("iteration desc, id desc").First(&conv).Error; err != nil {
		return false
	}
	qIdx := -1
	for i := len(conv.Messages) - 1; i >= 0; i-- {
		if conv.Messages[i].Role == models.ReactMessageRoleAgent && len(conv.Messages[i].Questions) > 0 {
			qIdx = i
			break
		}
	}
	if qIdx < 0 {
		return false
	}
	for i := qIdx + 1; i < len(conv.Messages); i++ {
		if conv.Messages[i].Role == models.ReactMessageRoleHuman && models.IsChoiceReply(conv.Messages[i].Text) {
			return true
		}
	}
	return false
}

// RemoveQueuedItem drops one waiting (not active) item by id and broadcasts queue_state.
func (e *Engine) RemoveQueuedItem(runID, producerID, itemID string) error {
	if q, owned, err := e.sessionQueue(context.Background(), runID, producerID); owned {
		if err != nil {
			return err
		}
		return q.RemoveQueued(itemID)
	}
	return e.removeLaneQueuedItem(runID, producerID, "", itemID)
}

func (e *Engine) removeLaneQueuedItem(runID, producerID, lane, itemID string) error {
	if strings.TrimSpace(itemID) == "" {
		return chatsession.ErrItemIDRequired
	}
	s := e.laneSession(runID, producerID, lane)
	if s == nil {
		return errReviewSessionMissing
	}
	return s.Remove(itemID)
}

// SteerQueuedItem handles one waiting item now (chatsession.Session.Steer):
// the running turn takes it when the agent supports that, otherwise the turn
// is interrupted and the item runs next.
func (e *Engine) SteerQueuedItem(ctx context.Context, runID, producerID, itemID string) (chatsession.SteerOutcome, error) {
	if q, owned, err := e.sessionQueue(ctx, runID, producerID); owned {
		if err != nil {
			return chatsession.SteerOutcomeUnset, err
		}
		return q.SteerQueued(ctx, itemID)
	}
	return e.steerLaneQueuedItem(ctx, runID, producerID, "", itemID)
}

func (e *Engine) steerLaneQueuedItem(ctx context.Context, runID, producerID, lane, itemID string) (chatsession.SteerOutcome, error) {
	s := e.laneSession(runID, producerID, lane)
	if s == nil {
		return chatsession.SteerOutcomeUnset, errReviewSessionMissing
	}
	out, err := s.Steer(ctx, itemID)
	if errors.Is(err, chatsession.ErrItemActive) {
		// It started on its own meanwhile; that is what steering asked for.
		return chatsession.SteerOutcomeNext, nil
	}
	return out, err
}

// ReorderQueuedItems sets the waiting FIFO to itemIDs order (must match exactly).
func (e *Engine) ReorderQueuedItems(runID, producerID string, itemIDs []string) error {
	if q, owned, err := e.sessionQueue(context.Background(), runID, producerID); owned {
		if err != nil {
			return err
		}
		return q.ReorderQueued(itemIDs)
	}
	return e.reorderLaneQueuedItems(runID, producerID, "", itemIDs)
}

func (e *Engine) reorderLaneQueuedItems(runID, producerID, lane string, itemIDs []string) error {
	if len(itemIDs) == 0 {
		return chatsession.ErrItemIDsRequired
	}
	s := e.laneSession(runID, producerID, lane)
	if s == nil {
		return errReviewSessionMissing
	}
	return s.Reorder(itemIDs)
}

// CancelReviewSession clears all not-yet-started queue items, requests ACP
// Cancel on the active turn (bridge PromptQueue cleared via session/cancel),
// and keeps the session parked for further edits. Does not AbortRun / RetireSession.
// Used by post-run review / gate hot-revise (#77 clear-queue semantics).
func (e *Engine) CancelReviewSession(runID, producerID string) error {
	return e.cancelReactSession(runID, producerID, true)
}

// CancelClarifyTurn stops only the in-flight clarify turn, keeps the pending
// FIFO, and lets the pump start the next item (Demo keep-queue+pump-next).
func (e *Engine) CancelClarifyTurn(runID, nodeID string) error {
	return e.cancelReactSession(runID, nodeID, false)
}

// CancelPreviewShareTurn stops the turn the public viewer actually observed,
// preserving the node's existing queue policy. It never creates an orphan
// session or falls back to cancelling whichever native turn is running now.
func (e *Engine) CancelPreviewShareTurn(runID, nodeID, turnID string) bool {
	s := e.laneSession(runID, nodeID, "")
	return s != nil && s.CancelActive(turnID, s.kind != models.ConversationKindClarify)
}

// cancelReactSession aborts the active turn. When clearQueue is true (review),
// pending items are dropped; when false (clarify), they remain and the pump continues.
func (e *Engine) cancelReactSession(runID, producerID string, clearQueue bool) error {
	ctx := context.Background()
	if q, owned, err := e.sessionQueue(ctx, runID, producerID); owned {
		if err != nil {
			return err
		}
		return q.CancelTurn(ctx, clearQueue)
	}
	return e.cancelLaneSession(runID, producerID, "", clearQueue)
}

func (e *Engine) cancelLaneSession(runID, producerID, lane string, clearQueue bool) error {
	if lane == "" {
		// Even an orphan cancellation owns a FIFO lease. A concurrent sender
		// must share its transition gate instead of creating a new provider
		// target between a nil lookup and the native cancel call.
		kind := models.ConversationKindReview
		if !clearQueue {
			kind = models.ConversationKindClarify
		}
		s, release := e.reviewSess.AcquireOrCreate(e.laneSessionKey(runID, producerID, lane), func() *reviewSession {
			return e.newReviewSession(runID, producerID, lane, "", kind)
		})
		defer release()
		s.Cancel(clearQueue)
		return nil
	}
	s := e.laneSession(runID, producerID, lane)
	if s == nil {
		// Still best-effort ACP cancel in case a turn is in flight without a session.
		e.cancelLaneProviderTurn(runID, producerID, lane)
		e.publishReviewLane(runID, producerID, lane, "queue_state", map[string]any{"waiting": 0, "items": []any{}, "busy": false})
		return nil
	}
	s.Cancel(clearQueue)
	return nil
}

func (e *Engine) cancelProviderTurn(runID, producerID string) {
	if cp, ok := e.provider.(runtime.ReviewTurnCanceller); ok {
		cp.CancelSessionTurn(runID, producerID)
	}
}

func (e *Engine) cancelLaneProviderTurn(runID, producerID, lane string) {
	if lane == "" {
		e.cancelProviderTurn(runID, producerID)
		return
	}
	if vp, ok := e.provider.(runtime.VisitorLaneProvider); ok {
		vp.CancelVisitorTurn(runID, producerID, lane)
	}
}

// executeClarifyTurn persists the human turn, runs provider.ReactReply (with
// cancelable ctx), persists the agent turn (marking interrupted on cancel), and
// finalizes the node when the agent is Done — mirroring the former sync ReactReply
// path but under the shared FIFO pump so refresh can resume busy/queue/stream.
// When item.RetryLast is set, the latest human is reused (trailing empty/failed
// agent is dropped) and no new human row is inserted (plan g2.1).
func (e *Engine) executeClarifyTurn(ctx context.Context, s *reviewSession, item *reviewQueueItem) (interrupted bool, err error) {
	unlock := e.lockResume(s.runID + ":" + s.producerID)
	defer unlock()

	c, loadErr := e.loadCtx(s.runID)
	if loadErr != nil {
		return false, loadErr
	}
	node := c.graph.FindNode(s.producerID)
	if node == nil || !node.Caps.Clarify() {
		return false, errReactNodeNotFound
	}

	var conv models.ReactConversation
	if cerr := e.db.Where("run_id = ? AND node_id = ?", s.runID, s.producerID).
		Order("iteration desc, id desc").First(&conv).Error; cerr != nil {
		return false, errNoReviewConversation
	}
	if conv.Done {
		return false, ErrReactAlreadyDone
	}
	if item.PreviewIteration != 0 && item.PreviewIteration != conv.Iteration {
		return false, ErrClarifyVisitEnded
	}
	// A turn queued or started during a visit that has since ended (run
	// cancelled / failed, or a ResumeFrom opened a new visit) must not touch
	// that visit's conversation or the run.
	if !e.clarifyVisitLive(s.runID, s.producerID, conv.Iteration) {
		log.Info().Str("run_id", s.runID).Str("node", s.producerID).Int("iteration", conv.Iteration).
			Msg("clarify turn dropped: its visit already ended")
		// A dropped Live request would otherwise stay generating forever, and
		// Live sessions are per run+node, so it would block the resumed
		// visit's confirm. Settle it like a request cancelled in the queue.
		if item.Live != nil {
			e.failCancelledQueuedLive(s.runID, s.producerID, item.Live.SID)
		}
		// The error reaches the page as the turn's error frame, so the
		// message is not lost silently. HTTP callers that hit the same
		// condition at enqueue get 409 clarify_visit_ended.
		// pump publishes it as a WS error frame with the same contract
		// (newReviewSession ErrorExtra), echoing the dropped turn.
		return false, &ClarifyVisitEndedError{
			AutoRetryOnResume: item.AutoRetryOnResume, NodeID: s.producerID, Iteration: conv.Iteration,
			ClientMessageID: item.ClientMessageID,
			Dropped:         &DroppedTurn{Text: item.Text, Images: item.Images, Annotations: item.Annotations},
		}
	}
	if item.Command.ChangesContext() {
		return e.saveContextCommand(ctx, &conv, item)
	}

	now := time.Now().Format(time.RFC3339)
	var humanMsg models.ReactMessage
	prompt := item.Effective
	if item.RetryLast {
		// Drop trailing empty/failed agent so the next agent reply overwrites it.
		if n := len(conv.Messages); n > 0 && models.RetryableReply(conv.Messages[n-1]) {
			conv.Messages = conv.Messages[:n-1]
		}
		if n := len(conv.Messages); n == 0 || conv.Messages[n-1].Role != models.ReactMessageRoleHuman {
			return false, errRetryNothing
		}
		// The retried request now belongs to this turn: one human row per turn.
		conv.Messages[len(conv.Messages)-1].TurnID = item.ID
		humanMsg = conv.Messages[len(conv.Messages)-1]
		// Ensure Effective uses the persisted human (item already carries it).
		logDB(e.db.Save(&conv), s.runID, "clarify retryLast drop failed agent")
		prompt = e.renderedReferences(node.EffectiveLanguage(), humanMsg.References, prompt)
	} else {
		prompt = e.pinTurnReferences(node.EffectiveLanguage(), s.runID, s.producerID, item)
		humanMsg = models.ReactMessage{
			Role: models.ReactMessageRoleHuman, Text: item.Text, At: now, TurnID: item.ID,
			ClientMessageID: item.ClientMessageID,
			Images:          item.Images, Annotations: item.Annotations, References: item.References, Live: item.Live,
			PreviewShared: item.PreviewIteration > 0,
		}
		conv.Messages = append(conv.Messages, humanMsg)
		logDB(e.db.Save(&conv), s.runID, "save clarify human turn (turn_begin)")
	}
	e.publishReact(s.runID, s.producerID)

	req := e.nodeReq(c, node)
	req.LiveTurn = item.LiveTurn
	req.UserSkill = item.Command.Skill
	req.WorkspaceChangeTurnID = item.ID
	req.WorkspaceChangeIteration = conv.Iteration
	e.prepareVisitModel(ctx, &req, &conv, s.runID, s.producerID)
	choiceAtPrompt := visitselection.Fields(&conv)
	force := item.Force
	var t runtime.ReactTurn
	if err := e.prepareLiveTurn(ctx, node.EffectiveLanguage(), s.runID, s.producerID, item); err != nil {
		t = runtime.ReactTurn{Msg: prompts.Text(node.EffectiveLanguage(), prompts.NodeLiveSetupFailed, prompts.Args{"Error": err}), Err: err}
	} else {
		t = e.provider.ReactReply(ctx, req, conv.Messages, withPageSession(node.EffectiveLanguage(), item.PageSession, prompt), item.Images, force)
	}

	cancelled := s.CancelRequested() || ctx.Err() != nil
	// The run may have been cancelled (or failed, or resumed into a new visit)
	// while the provider call was in flight. Cancel does not interrupt this
	// FIFO turn, so its reply would otherwise finish the stale visit and write
	// a terminal status over the cancelled — or already resumed — run. Treat
	// it as interrupted: keep the reply in the transcript, settle Live and
	// record feedback as interrupted, attribute usage to this visit, and stop.
	stale := !e.clarifyVisitLive(s.runID, s.producerID, conv.Iteration)
	if cancelled || stale || (item.Live != nil && (t.Interrupted || t.Err != nil)) {
		interrupted = true
	}
	if item.Live != nil {
		e.settleLiveAfterTurn(s.runID, s.producerID, item.Live.SID, interrupted)
	}

	for _, text := range t.Handoffs {
		conv.Messages = append(conv.Messages, models.ReactMessage{
			Role: models.ReactMessageRoleAgent, Text: text, At: time.Now().Format(time.RFC3339), Handoff: true,
			ClientMessageID: humanMsg.ClientMessageID, TurnID: item.ID, Outcome: models.OutcomeOK,
		})
	}
	body := models.ReplyRow(t.Events, t.Msg)
	agentMsg := models.ReactMessage{
		Role: models.ReactMessageRoleAgent, Text: t.Msg, At: time.Now().Format(time.RFC3339),
		ClientMessageID: humanMsg.ClientMessageID, TurnID: item.ID,
		Questions: t.Questions, Forms: t.Forms, Interrupted: interrupted,
		OpID: t.OpID, Tools: body.Tools, Parts: body.Parts,
	}
	applyReplyMetadata(&agentMsg, t)
	if interrupted && strings.TrimSpace(agentMsg.Text) == "" {
		agentMsg.Text = prompts.Text(node.EffectiveLanguage(), prompts.NodeReplyInterrupted, nil)
		agentMsg.FailureKind = models.ReplyFailureInterrupted
	}
	sealReplyOutcome(&agentMsg, t.Err)
	agentMsg.Files = e.deliveredTurnFiles(s.runID, s.producerID, item.ID)
	agentMsg.Outcome = models.ReplyOutcomeOf(agentMsg)
	conv.Messages = append(conv.Messages, agentMsg)
	e.rememberTurnRoute(&conv, &req, t)
	visitselection.New(e.db).KeepNewer(&conv, choiceAtPrompt)

	if interrupted {
		logDB(e.db.Save(&conv), s.runID, "save clarify agent turn (interrupted)")
		// Pin to this visit: after a ResumeFrom the latest StateRun is the
		// new visit's.
		e.flushMcpCallsAt(s.runID, s.producerID, conv.Iteration)
		e.flushTokenUsageAt(s.runID, s.producerID, conv.Iteration, t.Usage, t.UsageByModel)
		if stale {
			log.Info().Str("run_id", s.runID).Str("node", s.producerID).Int("iteration", conv.Iteration).
				Msg("clarify turn outcome dropped: its visit ended while the turn was in flight")
		} else {
			log.Info().Str("run_id", s.runID).Str("node", s.producerID).
				Msg("clarify turn interrupted by Cancel; queue kept for next item")
		}
		e.publishReact(s.runID, s.producerID)
		return true, nil
	}

	if !t.Done {
		logDB(e.db.Save(&conv), s.runID, "save clarify conversation")
		e.flushMcpCalls(s.runID, s.producerID)
		e.flushTokenUsage(s.runID, s.producerID, t.Usage, t.UsageByModel)
		e.publishReact(s.runID, s.producerID)
		return false, nil
	}

	conv.Done = true
	logDB(e.db.Save(&conv), s.runID, "finish clarify conversation")

	outcome := nodeOutcome{status: models.NodeRunStatusCompleted, result: &t.Result}
	detail := prompts.TraceReactDone
	if t.Err != nil {
		outcome = nodeOutcome{status: models.NodeRunStatusFailed, err: prompts.Message(node.EffectiveLanguage(), t.Err), outputMd: t.Msg,
			retryable: true, events: t.Events, usage: t.Usage, usageByModel: t.UsageByModel}
		detail = prompts.TraceReactFailed
	}
	r := e.finishNode(c, node, outcome,
		finishOpts{trigger: triggerConfirm, retire: true, conv: &conv, resumeDetail: detail})
	if r.next != "" {
		go e.resumeAdmitted(s.runID, r.next)
	}
	return false, nil
}

// executeReviewTurn persists the human turn, runs ReviseInPlace, persists the
// agent turn (marking interrupted on cancel), and refreshes outputs/gates.
func (e *Engine) executeReviewTurn(ctx context.Context, s *reviewSession, item *reviewQueueItem) (interrupted bool, err error) {
	// Serialize against force confirm on the same producer key.
	unlock := e.lockResume(s.runID + ":" + s.producerID)
	defer unlock()

	c, loadErr := e.loadCtx(s.runID)
	if loadErr != nil {
		return false, loadErr
	}
	producer := c.graph.FindNode(s.producerID)
	if producer == nil {
		return false, errReviewProducerMissing
	}
	rp, ok := e.provider.(runtime.ReviewProvider)
	if !ok {
		return false, apperr.New(http.StatusNotImplemented, apperr.ReactReviewUnsupported, "the execution backend does not support ReAct review", nil)
	}

	iter := c.iter[s.producerID]
	if iter < 1 {
		iter = 1
	}
	if item.PreviewIteration != 0 && item.PreviewIteration != iter {
		return false, apperr.New(http.StatusBadRequest, apperr.VisitEnded, "shared review visit ended", nil)
	}
	var conv models.ReactConversation
	cerr := e.db.Where("run_id = ? AND node_id = ? AND iteration = ?", s.runID, s.producerID, iter).
		Order("id desc").First(&conv).Error
	if cerr != nil {
		if item.Source == models.ReviewTurnSourceGate {
			conv = models.ReactConversation{RunID: s.runID, NodeID: s.producerID, Iteration: iter, Done: false,
				Messages: []models.ReactMessage{{Role: models.ReactMessageRoleAgent, Text: e.reviewSummaryMarkdown(c, producer),
					At: time.Now().Format(time.RFC3339), GateNodeID: item.GateNodeID}}}
			logDB(e.db.Create(&conv), s.runID, "seed gate-react producer conversation")
		} else {
			return false, errNoReviewConversation
		}
	}
	if conv.Done {
		return false, apperr.New(http.StatusConflict, apperr.ReviewSessionEnded, "the upstream review session has ended", nil)
	}
	if item.Command.ChangesContext() {
		return e.saveContextCommand(ctx, &conv, item)
	}

	// Turns of a gate hot-revise are tagged with the gate so read views can
	// attribute them to the gate visit rather than to the producer.
	gateTag := ""
	if item.Source == models.ReviewTurnSourceGate {
		gateTag = item.GateNodeID
	}
	now := time.Now().Format(time.RFC3339)
	prompt := e.pinTurnReferences(producer.EffectiveLanguage(), s.runID, s.producerID, item)
	conv.Messages = append(conv.Messages, models.ReactMessage{
		Role: models.ReactMessageRoleHuman, Text: item.Text, At: now, TurnID: item.ID,
		ClientMessageID: item.ClientMessageID,
		Images:          item.Images, Annotations: item.Annotations, References: item.References, Live: item.Live,
		PreviewShared: item.PreviewIteration > 0,
		GateNodeID:    gateTag,
	})
	logDB(e.db.Save(&conv), s.runID, "save review human turn (turn_begin)")

	humanMsg := conv.Messages[len(conv.Messages)-1]

	req := e.nodeReq(c, producer)
	req.LiveTurn = item.LiveTurn
	req.UserSkill = item.Command.Skill
	req.WorkspaceChangeTurnID = item.ID
	req.WorkspaceChangeIteration = conv.Iteration
	e.prepareVisitModel(ctx, &req, &conv, s.runID, s.producerID)
	choiceAtPrompt := visitselection.Fields(&conv)
	e.host.SetActiveReview(s.runID, true)

	// Publish react so UIs that refetch on turn_begin see the human bubble.
	e.publishReact(s.runID, s.producerID)

	var t runtime.ReactTurn
	if err := e.prepareLiveTurn(ctx, producer.EffectiveLanguage(), s.runID, s.producerID, item); err != nil {
		t = runtime.ReactTurn{Msg: prompts.Text(producer.EffectiveLanguage(), prompts.NodeLiveSetupFailed, prompts.Args{"Error": err}), Err: err}
	} else {
		t = rp.ReviseInPlace(ctx, req, conv.Messages, withPageSession(producer.EffectiveLanguage(), item.PageSession, prompt), item.Images)
	}

	cancelled := s.CancelRequested() || ctx.Err() != nil
	// Cancel and revise failure share Interrupted so UI never shows Done/已完成.
	// Surface failure in chat; do not fail the enqueue API or the Run.
	if cancelled || t.Err != nil {
		interrupted = true
	}

	for _, text := range t.Handoffs {
		conv.Messages = append(conv.Messages, models.ReactMessage{
			Role: models.ReactMessageRoleAgent, Text: text, At: time.Now().Format(time.RFC3339), Handoff: true,
			ClientMessageID: humanMsg.ClientMessageID, TurnID: item.ID, Outcome: models.OutcomeOK,
			GateNodeID: gateTag,
		})
	}
	body := models.ReplyRow(t.Events, t.Msg)
	agentMsg := models.ReactMessage{
		Role: models.ReactMessageRoleAgent, Text: t.Msg, At: time.Now().Format(time.RFC3339),
		ClientMessageID: humanMsg.ClientMessageID, TurnID: item.ID,
		Questions: t.Questions, Forms: t.Forms, Interrupted: interrupted,
		OpID: t.OpID, Tools: body.Tools, Parts: body.Parts,
		GateNodeID: gateTag,
	}
	applyReplyMetadata(&agentMsg, t)
	if interrupted && strings.TrimSpace(agentMsg.Text) == "" && t.Err != nil {
		agentMsg.Text = prompts.Text(producer.EffectiveLanguage(), prompts.NodeReplyInterrupted, nil)
		agentMsg.FailureKind = models.ReplyFailureInterrupted
	}
	sealReplyOutcome(&agentMsg, t.Err)
	agentMsg.Files = e.deliveredTurnFiles(s.runID, s.producerID, item.ID)
	agentMsg.Outcome = models.ReplyOutcomeOf(agentMsg)
	conv.Messages = append(conv.Messages, agentMsg)
	e.rememberTurnRoute(&conv, &req, t)
	visitselection.New(e.db).KeepNewer(&conv, choiceAtPrompt)
	logDB(e.db.Save(&conv), s.runID, "save review agent turn")

	e.flushMcpCalls(s.runID, s.producerID)
	if item.Live != nil {
		e.settleLiveAfterTurn(s.runID, s.producerID, item.Live.SID, interrupted)
	}
	e.flushTokenUsage(s.runID, s.producerID, t.Usage, t.UsageByModel)

	if interrupted {
		if cancelled {
			log.Info().Str("run_id", s.runID).Str("producer", s.producerID).
				Msg("review turn interrupted by Cancel; session kept parked")
		} else {
			log.Warn().Err(t.Err).Str("run_id", s.runID).Str("producer", s.producerID).
				Msg("review revise turn failed (session kept for retry)")
		}
		e.publishReact(s.runID, s.producerID)
		return true, nil
	}

	e.refreshProducerOutputs(c, producer)
	if item.Source == models.ReviewTurnSourceGate && item.GateNodeID != "" {
		e.refreshGateBodyAfterRevise(c, item.GateNodeID)
		e.appendTrace(c, models.TraceEntry{NodeID: item.GateNodeID, Event: models.TraceEventResume,
			Detail: c.runText(prompts.TraceReviewRevise, prompts.Args{"Node": s.producerID})})
		e.broker.Publish(s.runID, jsonMsg("artifact_edit", s.runID, item.GateNodeID))
	} else {
		e.refreshPendingGatesForProducer(c, s.producerID)
		e.broker.Publish(s.runID, jsonMsg("artifact_edit", s.runID, s.producerID))
	}
	e.publishReact(s.runID, s.producerID)
	return false, nil
}

func (e *Engine) refreshGateBodyAfterRevise(c *execCtx, gateNodeID string) {
	gateNode := c.graph.FindNode(gateNodeID)
	if gateNode == nil {
		return
	}
	var gate models.Gate
	if err := e.db.Where("run_id = ? AND node_id = ? AND resolved = ?", c.run.ID, gateNodeID, false).
		Order("id desc").First(&gate).Error; err != nil {
		return
	}
	c2, err2 := e.loadCtx(c.run.ID)
	if err2 != nil {
		log.Warn().Err(err2).Str("run_id", c.run.ID).Str("gate", gateNodeID).
			Msg("reload ctx after gate-react revise failed; gate body not refreshed")
		return
	}
	if bt, _ := gateNode.Config["body_template"].(string); strings.TrimSpace(bt) != "" {
		gate.BodyMd = e.interpolate(c2, bt)
		logDB(e.db.Save(&gate), c.run.ID, "refresh gate body after gate-react revise")
	}
}

// publishReview emits a chatsession control/event frame on the run
// broker, nested under type:"review" so LiveLog can ignore it while ClarifyChat
// / GateApproval consume queue_state / turn_begin / turn_done / error.
// ACP stream continues via existing type:"acp" (publishAcp) — dialogue surfaces
// filter by nodeId (producer).
func (e *Engine) publishReview(runID, nodeID, event string, extra map[string]any) {
	e.publishReviewLane(runID, nodeID, "", event, extra)
}

// publishReviewLane publishes a visitor lane's frames as type:"visitor" so
// run-detail / inbox surfaces (which switch on review/acp) never mix them into
// the node's own dialogue; only the public share filter unwraps them.
func (e *Engine) publishReviewLane(runID, nodeID, lane, event string, extra map[string]any) {
	if lane == "" {
		e.touchActivity(runID, false)
	}
	payload := map[string]any{
		"type": "review", "runId": runID, "nodeId": nodeID, "event": event,
	}
	for k, v := range extra {
		payload[k] = v
	}
	if lane != "" {
		payload["type"] = "visitor"
		payload["kind"] = "review"
		payload["lane"] = lane
	} else if event == chatsession.EventQueueState {
		e.attachSandboxState(runID, nodeID, payload)
	}
	msg, err := json.Marshal(payload)
	if err != nil {
		return
	}
	e.broker.Publish(runID, msg)
	e.noteDialogueControl(runID, nodeID, lane, event, payload)
}

// clarifyVisitLive reports whether the clarify visit (runID, nodeID,
// iteration) can still take a turn's outcome: the run is not terminal and that
// visit's StateRun is still active (running / waiting_human). Cancel finalizes
// active StateRuns, and ResumeFrom opens a new iteration, so either makes an
// older visit's in-flight turn stale.
func (e *Engine) clarifyVisitLive(runID, nodeID string, iteration int) bool {
	switch e.runStatus(runID) {
	case models.RunStatusCancelled, models.RunStatusFailed, models.RunStatusCompleted, models.RunStatusUnknown:
		return false
	case models.RunStatusQueued, models.RunStatusRunning, models.RunStatusWaitingHuman:
	}
	var sr models.StateRun
	if err := e.db.Select("status").Where("run_id = ? AND node_id = ? AND iteration = ?", runID, nodeID, iteration).
		Order("id desc").First(&sr).Error; err != nil {
		// No row for this visit (legacy / not yet written): fall back to the
		// run-status check above.
		return true
	}
	return sr.Status.IsActive()
}
