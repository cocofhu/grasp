package handlers

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"os"
	"strings"

	"github.com/cocofhu/grasp/internal/apperr"
	"github.com/cocofhu/grasp/internal/chatcmd"
	"github.com/cocofhu/grasp/internal/chatsession"
	"github.com/cocofhu/grasp/internal/engine"
	"github.com/cocofhu/grasp/internal/models"
	"github.com/cocofhu/grasp/internal/nodereg"
	"github.com/cocofhu/grasp/internal/runtime"
	"github.com/cocofhu/grasp/internal/services"
	shareapi "github.com/cocofhu/grasp/internal/share/api"
	gateshare "github.com/cocofhu/grasp/internal/share/presentation"
	"github.com/gin-gonic/gin"
)

const (
	headerShareToken   = "X-Gate-Share-Token"
	headerShareRequest = "X-Gate-Share-Requested"
)

type publicDecideBody struct {
	Token        string `json:"token"`
	Action       string `json:"action"`
	Comment      string `json:"comment"`
	Name         string `json:"name"`
	Nonce        string `json:"nonce"`
	AbortRunning bool   `json:"abortRunning"`
}

type publicReplyBody struct {
	Token       string                    `json:"token"`
	Text        string                    `json:"text"`
	Annotations []models.ReactAnnotation  `json:"annotations"`
	Images      []models.PromptImage      `json:"images"`
	References  []services.ReferenceInput `json:"references"`
	// Live is a Live variant request from the preview page; LiveCtx rides on
	// a plain message while a Live session is open.
	Live    *models.LiveEvent `json:"live"`
	LiveCtx *models.LiveCtx   `json:"liveCtx"`
	// ClientMessageID is the page's optional UUID for this turn; the dialogue
	// state echoes it so the page can replace its optimistic row.
	ClientMessageID string `json:"clientMessageId"`
}

type publicCancelBody struct {
	Token string `json:"token"`
}

type publicQueueBody struct {
	Token   string   `json:"token"`
	ItemID  string   `json:"itemId"`
	ItemIDs []string `json:"itemIds"`
}

// publicQueueRequest is one authorized edit of a share link's waiting queue.
type publicQueueRequest struct {
	publicQueueBody
	lookup        *shareapi.Lookup
	runID, nodeID string
	lane          string
}

func (h *Handlers) publicRateLimit(c *gin.Context, bucket gateshare.RateBucket) bool {
	if h.GateShareLimiter == nil {
		return true
	}
	if h.GateShareLimiter.AllowBucket(c.ClientIP(), bucket) {
		return true
	}
	writePublicError(c, apperr.New(http.StatusTooManyRequests, apperr.RateLimited, "too many requests", nil), nil)
	return false
}

func (h *Handlers) PublicGatePreview(c *gin.Context) {
	applyPublicSecurityHeaders(c)
	if !h.publicRateLimit(c, gateshare.RateBucketPreview) {
		return
	}
	if h.GateShare == nil || h.Eng == nil {
		writeLegacyError(c, apperr.New(http.StatusServiceUnavailable, apperr.ShareUnavailable, "The sharing service is unavailable", nil), "unavailable", nil)
		return
	}
	token := strings.TrimSpace(c.GetHeader(headerShareToken))
	if token == "" || !gateshare.ValidCredentialShape(token) {
		c.JSON(http.StatusOK, gin.H{"status": "invalid"})
		return
	}
	lookup, st, err := h.GateShare.Approval.LookupByToken(c.Request.Context(), token)
	if err != nil || lookup == nil || st == shareapi.StateNone {
		c.JSON(http.StatusOK, gin.H{"status": "invalid"})
		return
	}
	silentPoll := strings.EqualFold(strings.TrimSpace(c.GetHeader(gateshare.HeaderSilentPoll)), "1")
	issueNonce := strings.EqualFold(strings.TrimSpace(c.GetHeader(gateshare.HeaderIssueNonce)), "1")
	nonce := ""
	if gateshare.WantPreviewNonce(silentPoll, issueNonce) {
		var err error
		nonce, err = h.GateShareNonces.Issue(c.Request.Context(), lookup.Link.TokenHash)
		if err != nil {
			writeLegacyError(c, apperr.Wrap(err, http.StatusInternalServerError, apperr.ShareNonceFailed, "The approval form could not be opened. Reload the page and try again", nil), "unavailable", nil)
			return
		}
	}
	kind := publicShareKind(lookup)
	if st != shareapi.StateActive {
		out := gin.H{"status": st, "kind": kind}
		if nonce != "" {
			out["nonce"] = nonce
		}
		c.JSON(http.StatusOK, out)
		return
	}
	lane, ok := h.requestLane(c, token, lookup)
	if !ok {
		return
	}
	known := gateshare.SparsePreviewKnown{
		VisualHTML: strings.TrimSpace(c.GetHeader(gateshare.HeaderKnownVisualHTMLHash)),
		Upstream:   strings.TrimSpace(c.GetHeader(gateshare.HeaderKnownUpstreamHash)),
		Structured: strings.TrimSpace(c.GetHeader(gateshare.HeaderKnownStructuredHash)),
		Turns:      strings.TrimSpace(c.GetHeader(gateshare.HeaderKnownTurnsHash)),
	}
	if kind == shareapi.KindReview {
		visual, structName, structContent := h.publicReviewArtifacts(lookup)
		extras := h.publicReviewExtras(lookup, lane, visual, structName)
		dto := gateshare.BuildReviewPreviewDTO(st, lookup, visual, structName, structContent, nonce, extras)
		gateshare.ApplySparsePreview(&dto, known)
		c.JSON(http.StatusOK, dto)
		return
	}
	visual, structName, structContent := h.publicGateArtifacts(lookup)
	extras := h.publicGateExtras(lookup, lane, visual, structName)
	dto := gateshare.BuildPreviewDTO(st, lookup, visual, structName, structContent, nonce, extras)
	gateshare.ApplySparsePreview(&dto, known)
	c.JSON(http.StatusOK, dto)
}

// PublicGateUpstream returns the sanitized full upstream doc (≤64KiB) on demand.
// Open/poll preview never embeds upstream.doc; enlarge/expand uses this route.
func (h *Handlers) PublicGateUpstream(c *gin.Context) {
	applyPublicSecurityHeaders(c)
	if !h.publicRateLimit(c, gateshare.RateBucketPreview) {
		return
	}
	if h.GateShare == nil || h.Eng == nil {
		writeLegacyError(c, apperr.New(http.StatusServiceUnavailable, apperr.ShareUnavailable, "The sharing service is unavailable", nil), "unavailable", nil)
		return
	}
	token := strings.TrimSpace(c.GetHeader(headerShareToken))
	if token == "" || !gateshare.ValidTokenShape(token) {
		c.JSON(http.StatusOK, gin.H{"status": "invalid"})
		return
	}
	lookup, st, err := h.GateShare.Approval.LookupByToken(c.Request.Context(), token)
	if err != nil || lookup == nil || st == shareapi.StateNone {
		c.JSON(http.StatusOK, gin.H{"status": "invalid"})
		return
	}
	if st != shareapi.StateActive {
		c.JSON(http.StatusOK, gin.H{"status": st})
		return
	}
	kind := publicShareKind(lookup)
	var structName string
	if kind == shareapi.KindReview {
		_, structName, _ = h.publicReviewArtifacts(lookup)
	} else {
		_, structName, _ = h.publicGateArtifacts(lookup)
	}
	upName, upContent := h.publicUpstreamArtifact(lookup.Link.RunID, structName)
	up := gateshare.SanitizeUpstream(upName, upContent)
	if up == nil {
		c.JSON(http.StatusOK, gin.H{"status": shareapi.StateActive, "upstream": nil})
		return
	}
	c.JSON(http.StatusOK, gin.H{"status": shareapi.StateActive, "upstream": up})
}

func (h *Handlers) PublicGateReply(c *gin.Context) {
	applyPublicSecurityHeaders(c)
	if !h.publicRateLimit(c, gateshare.RateBucketPreview) {
		return
	}
	if h.GateShare == nil || h.Eng == nil {
		writeLegacyError(c, apperr.New(http.StatusServiceUnavailable, apperr.ShareUnavailable, "The sharing service is unavailable", nil), "unavailable", nil)
		return
	}
	if !h.checkPublicCSRF(c) {
		writePublicError(c, errPublicCSRF, nil)
		return
	}
	var body publicReplyBody
	if err := c.ShouldBindJSON(&body); err != nil {
		writeLegacyError(c, errInvalidRequestBody, "invalid_body", nil)
		return
	}
	if !validClientMessageID(body.ClientMessageID) {
		writeLegacyError(c, errInvalidRequestBody, "invalid_body", nil)
		return
	}
	token := strings.TrimSpace(body.Token)
	if token == "" || !gateshare.ValidCredentialShape(token) {
		c.JSON(http.StatusOK, gin.H{"status": "invalid"})
		return
	}
	lookup, st, err := h.GateShare.Approval.LookupByToken(c.Request.Context(), token)
	if err != nil || lookup == nil || st != shareapi.StateActive {
		c.JSON(http.StatusOK, gin.H{"status": publicShareStatus(st)})
		return
	}
	if !gateshare.Allow(lookup.Link.PermissionPreset, gateshare.ActionReply) {
		writePublicError(c, errPublicReplyDenied, nil)
		return
	}
	lane, ok := h.requestLane(c, token, lookup)
	if !ok {
		return
	}
	owner := h.publicTurnOwner(c.Request.Context(), token, lane)
	kind := publicShareKind(lookup)
	var refs []models.MessageReference
	if len(body.References) > 0 {
		user, allowed := h.ownerEmbedUser(c.Request.Context(), token, lookup.Link.RunID, lookup.Link.NodeID)
		if !allowed || body.Live != nil {
			writeLegacyError(c, apperr.New(http.StatusForbidden, apperr.ShareReferencesDenied, "This link does not allow references in this reply", nil), "reference_scope_unavailable", nil)
			return
		}
		c.Set(soloEmbedUserKey, user)
		refs, ok = h.prepareRunReferences(c, lookup.Link.RunID, lookup.Link.NodeID, body.References)
		if !ok {
			return
		}
	}
	if body.Live != nil {
		if !gateshare.Allow(lookup.Link.PermissionPreset, gateshare.ActionLive) {
			writePublicError(c, errPublicLiveDenied, nil)
			return
		}
		if kind != shareapi.KindReview {
			writePublicError(c, apperr.New(http.StatusBadRequest, apperr.LiveUnsupported, "this link does not support Live variants", nil), nil)
			return
		}
		sess, err := h.Eng.ReactLiveWithAttachmentsAs(owner, lookup.Link.RunID, lookup.Link.NodeID, *body.Live, body.Images, body.Annotations)
		if err != nil {
			h.writePublicReactErr(c, err)
			return
		}
		c.JSON(http.StatusOK, gin.H{"status": apiStatusAccepted, "kind": shareapi.KindReview, "live": publicLiveSession(sess)})
		return
	}
	text := strings.TrimSpace(body.Text)
	if text == "" && len(body.Annotations) == 0 && len(body.Images) == 0 && len(refs) == 0 {
		writePublicError(c, apperr.New(http.StatusBadRequest, apperr.EmptyReply, "a revision note or annotation is required", nil), nil)
		return
	}
	if chatcmd.Parse(text).Name != "" {
		body.LiveCtx = nil
	}
	if lane != "" && body.LiveCtx == nil {
		h.publicVisitorReply(c, lookup, lane, owner, text, body)
		return
	}
	if kind == shareapi.KindReview {
		allowLive := gateshare.Allow(lookup.Link.PermissionPreset, gateshare.ActionLive)
		if err := h.Eng.ReactReplyLiveCtxWithPermissionIDAs(owner, lookup.Link.RunID, lookup.Link.NodeID, body.ClientMessageID, text, body.Images, body.Annotations, body.LiveCtx, allowLive, refs...); err != nil {
			h.writePublicReactErr(c, err)
			return
		}
		c.JSON(http.StatusOK, gin.H{"status": apiStatusAccepted, "kind": shareapi.KindReview})
		return
	}
	if err := h.Eng.GateReactReviseIDAs(owner, lookup.Link.RunID, lookup.Link.NodeID, body.ClientMessageID, text, body.Images, body.Annotations, refs...); err != nil {
		h.writePublicReactErr(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"status": apiStatusAccepted, "kind": shareapi.KindHumanGate})
}

func (h *Handlers) publicVisitorReply(c *gin.Context, lookup *shareapi.Lookup, lane, owner, text string, body publicReplyBody) {
	kind := publicShareKind(lookup)
	t := engine.VisitorTarget{
		LinkID: lookup.Link.ID, RunID: lookup.Link.RunID, Lane: lane, Owner: owner,
		ProducerID: lookup.Link.NodeID, Source: string(models.ReviewTurnSourceNode), ClientMessageID: body.ClientMessageID,
	}
	if kind != shareapi.KindReview {
		producerID, alive := h.Eng.GateReactInfo(lookup.Link.RunID, lookup.Link.NodeID)
		if producerID == "" || !alive {
			writePublicError(c, errPublicSessionCold, gin.H{"status": "cold"})
			return
		}
		t.ProducerID, t.Source, t.GateNodeID = producerID, string(models.ReviewTurnSourceGate), lookup.Link.NodeID
	}
	if _, err := h.Eng.EnqueueVisitorTurn(t, text, body.Images, body.Annotations); err != nil {
		if writeVisitorsFull(c, err) {
			return
		}
		h.writePublicReactErr(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"status": apiStatusAccepted, "kind": kind})
}

func (h *Handlers) PublicGateCancel(c *gin.Context) {
	applyPublicSecurityHeaders(c)
	if !h.publicRateLimit(c, gateshare.RateBucketPreview) {
		return
	}
	if h.GateShare == nil || h.Eng == nil {
		writeLegacyError(c, apperr.New(http.StatusServiceUnavailable, apperr.ShareUnavailable, "The sharing service is unavailable", nil), "unavailable", nil)
		return
	}
	if !h.checkPublicCSRF(c) {
		writePublicError(c, errPublicCSRF, nil)
		return
	}
	var body publicCancelBody
	if err := c.ShouldBindJSON(&body); err != nil {
		writeLegacyError(c, errInvalidRequestBody, "invalid_body", nil)
		return
	}
	token := strings.TrimSpace(body.Token)
	if token == "" || !gateshare.ValidCredentialShape(token) {
		c.JSON(http.StatusOK, gin.H{"status": "invalid"})
		return
	}
	lookup, st, err := h.GateShare.Approval.LookupByToken(c.Request.Context(), token)
	if err != nil || lookup == nil || st != shareapi.StateActive {
		c.JSON(http.StatusOK, gin.H{"status": publicShareStatus(st)})
		return
	}
	if !gateshare.Allow(lookup.Link.PermissionPreset, gateshare.ActionCancel) {
		writePublicError(c, apperr.New(http.StatusForbidden, apperr.ShareCancelDenied, "this link does not allow cancelling the session", nil), nil)
		return
	}
	lane, ok := h.requestLane(c, token, lookup)
	if !ok {
		return
	}
	kind := publicShareKind(lookup)
	if lane != "" {
		runID, producerID, err := h.publicShareQueueTarget(lookup)
		if err != nil {
			writePublicError(c, errPublicCancelCold, nil)
			return
		}
		if err := h.Eng.CancelVisitorTurn(runID, producerID, lane); err != nil {
			h.writePublicReactErr(c, err)
			return
		}
		c.JSON(http.StatusOK, gin.H{"status": apiStatusOK, "kind": kind})
		return
	}
	if kind == shareapi.KindReview {
		var err error
		if lookup.Node != nil && lookup.Node.Caps.Clarify() {
			err = h.Eng.CancelClarifyTurn(lookup.Link.RunID, lookup.Link.NodeID)
		} else {
			err = h.Eng.CancelReviewSession(lookup.Link.RunID, lookup.Link.NodeID)
		}
		if err != nil {
			h.writePublicReactErr(c, err)
			return
		}
		c.JSON(http.StatusOK, gin.H{"status": apiStatusOK, "kind": shareapi.KindReview})
		return
	}
	producerID, alive := h.Eng.GateReactInfo(lookup.Link.RunID, lookup.Link.NodeID)
	if producerID == "" || !alive {
		writePublicError(c, errPublicCancelCold, nil)
		return
	}
	if err := h.Eng.CancelReviewSession(lookup.Link.RunID, producerID); err != nil {
		h.writePublicReactErr(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"status": apiStatusOK, "kind": shareapi.KindHumanGate})
}

func (h *Handlers) publicShareQueueTarget(lookup *shareapi.Lookup) (runID, nodeID string, err error) {
	kind := publicShareKind(lookup)
	if kind == shareapi.KindReview {
		return lookup.Link.RunID, lookup.Link.NodeID, nil
	}
	producerID, alive := h.Eng.GateReactInfo(lookup.Link.RunID, lookup.Link.NodeID)
	if producerID == "" || !alive {
		return "", "", errReviewSessionGone
	}
	return lookup.Link.RunID, producerID, nil
}

// openPublicQueueRequest authorizes a visitor's edit of the share link's
// waiting queue. It writes the response itself when ok is false; the link must
// allow every one of actions.
func (h *Handlers) openPublicQueueRequest(c *gin.Context, denied *apperr.Error, actions ...string) (req publicQueueRequest, ok bool) {
	applyPublicSecurityHeaders(c)
	if !h.publicRateLimit(c, gateshare.RateBucketPreview) {
		return req, false
	}
	if h.GateShare == nil || h.Eng == nil {
		writeLegacyError(c, apperr.New(http.StatusServiceUnavailable, apperr.ShareUnavailable, "The sharing service is unavailable", nil), "unavailable", nil)
		return req, false
	}
	if !h.checkPublicCSRF(c) {
		writePublicError(c, errPublicCSRF, nil)
		return req, false
	}
	if err := c.ShouldBindJSON(&req.publicQueueBody); err != nil {
		writeLegacyError(c, errInvalidRequestBody, "invalid_body", nil)
		return req, false
	}
	token := strings.TrimSpace(req.Token)
	if token == "" || !gateshare.ValidCredentialShape(token) {
		c.JSON(http.StatusOK, gin.H{"status": "invalid"})
		return req, false
	}
	lookup, st, err := h.GateShare.Approval.LookupByToken(c.Request.Context(), token)
	if err != nil || lookup == nil || st != shareapi.StateActive {
		c.JSON(http.StatusOK, gin.H{"status": publicShareStatus(st)})
		return req, false
	}
	for _, action := range actions {
		if !gateshare.Allow(lookup.Link.PermissionPreset, action) {
			writePublicError(c, denied, nil)
			return req, false
		}
	}
	if req.lane, ok = h.requestLane(c, token, lookup); !ok {
		return req, false
	}
	if req.runID, req.nodeID, err = h.publicShareQueueTarget(lookup); err != nil {
		h.writePublicReactErr(c, err)
		return req, false
	}
	req.lookup = lookup
	return req, true
}

func (h *Handlers) PublicGateQueueRemove(c *gin.Context) {
	q, ok := h.openPublicQueueRequest(c, errPublicReplyDenied, gateshare.ActionReply)
	if !ok {
		return
	}
	var err error
	if q.lane != "" {
		err = h.Eng.RemoveVisitorQueuedItem(q.runID, q.nodeID, q.lane, q.ItemID)
	} else {
		err = h.Eng.RemoveQueuedItem(q.runID, q.nodeID, q.ItemID)
	}
	if err != nil {
		h.writePublicReactErr(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"status": apiStatusOK, "kind": publicShareKind(q.lookup)})
}

// PublicGateQueueSteer handles one waiting item now. Steering may interrupt
// the running turn, so the link must allow both replying and cancelling.
func (h *Handlers) PublicGateQueueSteer(c *gin.Context) {
	q, ok := h.openPublicQueueRequest(c, apperr.New(http.StatusForbidden, apperr.ShareProcessDenied, "this link does not allow processing messages right away", nil), gateshare.ActionReply, gateshare.ActionCancel)
	if !ok {
		return
	}
	var outcome chatsession.SteerOutcome
	var err error
	if q.lane != "" {
		outcome, err = h.Eng.SteerVisitorQueuedItem(c.Request.Context(), q.runID, q.nodeID, q.lane, q.ItemID)
	} else {
		outcome, err = h.Eng.SteerQueuedItem(c.Request.Context(), q.runID, q.nodeID, q.ItemID)
	}
	if err != nil {
		h.writePublicReactErr(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"status": apiStatusOK, "steer": outcome, "kind": publicShareKind(q.lookup)})
}

func (h *Handlers) PublicGateQueueReorder(c *gin.Context) {
	q, ok := h.openPublicQueueRequest(c, errPublicReplyDenied, gateshare.ActionReply)
	if !ok {
		return
	}
	var err error
	if q.lane != "" {
		err = h.Eng.ReorderVisitorQueuedItems(q.runID, q.nodeID, q.lane, q.ItemIDs)
	} else {
		err = h.Eng.ReorderQueuedItems(q.runID, q.nodeID, q.ItemIDs)
	}
	if err != nil {
		h.writePublicReactErr(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"status": apiStatusOK, "kind": publicShareKind(q.lookup)})
}

func (h *Handlers) writePublicReactErr(c *gin.Context, err error) {
	if err == nil {
		return
	}
	if errors.Is(err, engine.ErrUpstreamSessionGone) || errors.Is(err, runtime.ErrNoParkedSession) {
		writePublicError(c, errPublicSessionCold, gin.H{"status": "cold"})
		return
	}
	if errors.Is(err, engine.ErrReactAlreadyDone) {
		writePublicError(c, apperr.New(http.StatusOK, apperr.AlreadyDone, "session has already ended", nil), gin.H{"status": shareapi.StateUsed})
		return
	}
	writePublicOperationError(c, err, errPublicReactFailed, string(apperr.ReactFailed))
}

func (h *Handlers) PublicGateDecide(c *gin.Context) {
	applyPublicSecurityHeaders(c)
	if !h.publicRateLimit(c, gateshare.RateBucketDecide) {
		return
	}
	if h.GateShare == nil || h.Eng == nil || h.GateShareNonces == nil {
		writeLegacyError(c, apperr.New(http.StatusServiceUnavailable, apperr.ShareUnavailable, "The sharing service is unavailable", nil), "unavailable", nil)
		return
	}
	if !h.checkPublicCSRF(c) {
		writePublicError(c, errPublicCSRF, nil)
		return
	}
	var body publicDecideBody
	if err := c.ShouldBindJSON(&body); err != nil {
		writeLegacyError(c, errInvalidRequestBody, "invalid_body", nil)
		return
	}
	token := strings.TrimSpace(body.Token)
	if token == "" || !gateshare.ValidTokenShape(token) {
		c.JSON(http.StatusOK, gin.H{"status": "invalid"})
		return
	}
	lookup, st, err := h.GateShare.Approval.LookupByToken(c.Request.Context(), token)
	if err != nil || lookup == nil {
		c.JSON(http.StatusOK, gin.H{"status": "invalid"})
		return
	}
	if st != shareapi.StateActive && st != shareapi.StateUsed {
		c.JSON(http.StatusOK, gin.H{"status": st})
		return
	}
	// Enforce link preset before nonce CAS / ConsumeCAS so react_only cannot
	// burn the one-shot token or advance the gate via direct decide.
	if st == shareapi.StateActive && !gateshare.Allow(lookup.Link.PermissionPreset, gateshare.ActionDecide) {
		writePublicError(c, apperr.New(http.StatusForbidden, apperr.ShareDecisionDenied, "this link only allows ReAct replies", nil), nil)
		return
	}
	kind := publicShareKind(lookup)
	comment, name := "", ""
	if kind != shareapi.KindReview && st == shareapi.StateActive {
		var ok bool
		comment, ok = gateshare.ClampComment(body.Comment)
		if !ok {
			writeLegacyError(c, apperr.New(http.StatusBadRequest, apperr.ShareCommentTooLong, "The approval comment is too long", nil), "comment_too_long", nil)
			return
		}
		name, ok = gateshare.ClampExternalName(body.Name)
		if !ok {
			writeLegacyError(c, apperr.New(http.StatusBadRequest, apperr.ShareVisitorNameTooLong, "The visitor name is too long", nil), "name_too_long", nil)
			return
		}
		if comment == "" || name == "" {
			writePublicError(c, errPublicAuditMissing, nil)
			return
		}
	}
	if !h.GateShareNonces.Consume(c.Request.Context(), lookup.Link.TokenHash, strings.TrimSpace(body.Nonce)) {
		writePublicError(c, errPublicNonce, nil)
		return
	}
	lane, _ := h.publicLane(c.Request.Context(), token, lookup, c.GetHeader(headerShareVisitor))
	if kind == shareapi.KindReview {
		h.publicReviewDecide(c, lookup, token, lane, strings.TrimSpace(body.Action), body.AbortRunning)
		return
	}
	action := strings.TrimSpace(body.Action)
	res, err := h.Eng.ResumeGateExternal(h.GateShare.Approval, token, action, comment, name)
	if err != nil {
		if errors.Is(err, gateshare.ErrAuditRequired) || errors.Is(err, gateshare.ErrCommentRequired) || errors.Is(err, gateshare.ErrNameRequired) {
			writePublicError(c, errPublicAuditMissing, nil)
			return
		}
		if errors.Is(err, gateshare.ErrActionConflict) && res != nil {
			writeLegacyError(c, apperr.New(http.StatusConflict, apperr.ShareDecisionConflict, "This link has already been used for a different decision", nil), "conflict", gin.H{"status": shareapi.StateUsed, "action": res.Action})
			return
		}
		if errors.Is(err, gateshare.ErrNotActive) && res != nil {
			c.JSON(http.StatusOK, gin.H{"status": res.Status})
			return
		}
		if errors.Is(err, gateshare.ErrTokenInvalid) {
			c.JSON(http.StatusOK, gin.H{"status": "invalid"})
			return
		}
		if errors.Is(err, gateshare.ErrNoStandardAction) {
			writePublicError(c, errPublicUnsupportedAction, nil)
			return
		}
		writePublicOperationError(c, err, errPublicDecisionFailed, "submit_failed")
		return
	}
	if res.Link != nil {
		if !res.AlreadyProcessed {
			h.GateShare.Approval.RecordUsedLane(c.Request.Context(), res.Link.ID, lane)
			go h.Eng.RetireVisitorLanesForLink(res.Link.ID)
		}
		h.GateShare.Approval.RecordUseAudit(c.Request.Context(), res.Link.RunID, res.Link.NodeID, res.Action, name,
			gateshare.MaskIP(c.ClientIP()), gateshare.SummarizeUA(c.Request.UserAgent()),
			res.Link.CreatedAt, res.Link.ExpiresAt, res.Link.RevokedAt, res.Link.UsedAt,
		)
	}
	out := gin.H{"status": res.Status, "action": res.Action}
	if res.AlreadyProcessed {
		out["alreadyProcessed"] = true
	}
	c.JSON(http.StatusOK, out)
}

func (h *Handlers) PublicGateApprovalPage(c *gin.Context) {
	applyPublicSecurityHeaders(c)
	c.Header("Content-Type", "text/html; charset=utf-8")
	b, err := os.ReadFile("./web/dist/index.html")
	if err != nil {
		// Missing dist (tests / fresh checkout): still emit security headers.
		c.String(http.StatusOK, "<!doctype html><html><head><meta charset=\"utf-8\"><title>Grasp</title></head><body></body></html>")
		return
	}
	c.Data(http.StatusOK, "text/html; charset=utf-8", b)
}

func publicShareStatus(state shareapi.LinkState) string {
	if state == shareapi.StateUnset {
		return "invalid"
	}
	return string(state)
}

func publicShareKind(lookup *shareapi.Lookup) shareapi.LinkKind {
	if lookup == nil {
		return shareapi.KindHumanGate
	}
	if shareapi.LinkKind(strings.TrimSpace(string(lookup.Kind))) == shareapi.KindReview {
		return shareapi.KindReview
	}
	if shareapi.LinkKind(strings.TrimSpace(string(lookup.Link.Kind))) == shareapi.KindReview {
		return shareapi.KindReview
	}
	return shareapi.KindHumanGate
}

func (h *Handlers) publicReviewDecide(c *gin.Context, lookup *shareapi.Lookup, token, lane, action string, abortRunning bool) {
	if action == "" {
		action = "confirm"
	}
	if action != string(models.GateActionKeywordConfirm) && action != string(models.GateActionKeywordPass) {
		writePublicError(c, errPublicUnsupportedAction, nil)
		return
	}
	res, err := h.Eng.ResumeReviewExternalOpts(h.GateShare.Approval, token, action, abortRunning)
	if err != nil {
		if errors.Is(err, engine.ErrSandboxBusy) {
			writeReactReplyError(c, err)
			return
		}
		if errors.Is(err, gateshare.ErrReviewBusy) {
			writePublicError(c, apperr.New(http.StatusOK, apperr.ReviewBusy, "a review is in progress", nil), gin.H{"status": models.ExternalResumeStatusBusy})
			return
		}
		if errors.Is(err, gateshare.ErrReviewValidation) {
			writePublicError(c, apperr.New(http.StatusOK, apperr.ReviewValidationFailed, "artifact validation failed; the link is still valid", nil), gin.H{"status": models.ExternalResumeStatusValidationFailed})
			return
		}
		if errors.Is(err, gateshare.ErrActionConflict) && res != nil {
			writeLegacyError(c, apperr.New(http.StatusConflict, apperr.ShareDecisionConflict, "This link has already been used for a different decision", nil), "conflict", gin.H{"status": models.ExternalResumeStatusUsed, "action": res.Action})
			return
		}
		if errors.Is(err, gateshare.ErrNotActive) && res != nil {
			c.JSON(http.StatusOK, gin.H{"status": res.Status})
			return
		}
		if errors.Is(err, gateshare.ErrTokenInvalid) {
			c.JSON(http.StatusOK, gin.H{"status": "invalid"})
			return
		}
		if errors.Is(err, gateshare.ErrNoStandardAction) || errors.Is(err, gateshare.ErrNotReviewSession) {
			writePublicError(c, errPublicUnsupportedAction, nil)
			return
		}
		writePublicOperationError(c, err, errPublicDecisionFailed, "submit_failed")
		return
	}
	if res.Link != nil {
		if !res.AlreadyProcessed {
			h.GateShare.Approval.RecordUsedLane(c.Request.Context(), res.Link.ID, lane)
			go h.Eng.RetireVisitorLanesForLink(res.Link.ID)
		}
		h.GateShare.Approval.RecordUseAudit(c.Request.Context(), res.Link.RunID, res.Link.NodeID, res.Action, "",
			gateshare.MaskIP(c.ClientIP()), gateshare.SummarizeUA(c.Request.UserAgent()),
			res.Link.CreatedAt, res.Link.ExpiresAt, res.Link.RevokedAt, res.Link.UsedAt,
		)
	}
	out := gin.H{"status": res.Status, "action": res.Action, "kind": shareapi.KindReview}
	if res.AlreadyProcessed {
		out["alreadyProcessed"] = true
	}
	c.JSON(http.StatusOK, out)
}

func (h *Handlers) publicReviewArtifacts(lookup *shareapi.Lookup) (visualHTML, structName, structContent string) {
	if lookup == nil || h.Arts == nil || lookup.Node == nil {
		return "", "", ""
	}
	for _, sc := range nodereg.DeclaredSchemas(lookup.Node.Caps) {
		name := strings.TrimSpace(sc.ArtifactName)
		if name == "" {
			continue
		}
		a, ok := h.Arts.GetRecord(context.Background(), lookup.Link.RunID, name)
		if !ok || a.PrivateFile {
			continue
		}
		if sc.Name == models.SchemaPage {
			return a.Content, "", ""
		}
		return "", name, a.Content
	}
	return "", "", ""
}

func (h *Handlers) publicReviewExtras(lookup *shareapi.Lookup, lane, visualHTML, structName string) gateshare.PreviewExtras {
	ex := gateshare.PreviewExtras{}
	if lookup == nil {
		return ex
	}
	runID, nodeID := lookup.Link.RunID, lookup.Link.NodeID
	if strings.TrimSpace(visualHTML) != "" {
		ex.ProductKind = gateshare.ProductKindVisual
		ex.ProductName = "page.html"
	} else if strings.TrimSpace(structName) != "" {
		ex.ProductKind = gateshare.ProductKindStructured
		ex.ProductName = structName
	}
	if lookup.Node != nil && lookup.Node.Caps.CanPreview() {
		ex.Preview = h.publicAppPreview(runID, nodeID)
		if ex.ProductKind == gateshare.ProductKindUnset {
			ex.ProductKind = gateshare.ProductKindAppPreview
		}
	}
	ex.Turns = h.publicLaneTurns(lookup, nodeID, lane)
	ex.Dialogue = h.publicDialogueValue(runID, nodeID, lane, lookup.Link.ID)
	ex.ReactSessionAlive = h.Eng != nil && h.Eng.HasLiveReviewSession(runID, nodeID)
	if ex.ReactSessionAlive {
		h.publicLaneSession(&ex, runID, nodeID, lane)
	}
	ex.UpstreamName, ex.UpstreamContent = h.publicUpstreamArtifact(runID, structName)
	return ex
}

func (h *Handlers) publicGateExtras(lookup *shareapi.Lookup, lane, visualHTML, structName string) gateshare.PreviewExtras {
	ex := gateshare.PreviewExtras{}
	if lookup == nil {
		return ex
	}
	runID, gateID := lookup.Link.RunID, lookup.Link.NodeID
	if strings.TrimSpace(visualHTML) != "" {
		ex.ProductKind = gateshare.ProductKindVisual
		ex.ProductName = "page.html"
	} else if strings.TrimSpace(structName) != "" {
		ex.ProductKind = gateshare.ProductKindStructured
		ex.ProductName = structName
	}
	producerID, alive := "", false
	if h.Eng != nil {
		producerID, alive = h.Eng.GateReactInfo(runID, gateID)
	}
	if producerID == "" {
		producerID = h.publicGateProducerID(lookup)
	}
	if producerID != "" {
		ex.Turns = h.publicLaneTurns(lookup, producerID, lane)
		ex.Dialogue = h.publicDialogueValue(runID, producerID, lane, lookup.Link.ID)
	}
	ex.ReactSessionAlive = alive
	if alive {
		h.publicLaneSession(&ex, runID, producerID, lane)
	}
	ex.UpstreamName, ex.UpstreamContent = h.publicUpstreamArtifact(runID, structName)
	return ex
}

func (h *Handlers) publicGateProducerID(lookup *shareapi.Lookup) string {
	if lookup == nil || lookup.Node == nil {
		return ""
	}
	up := strings.TrimSpace(lookup.Gate.UpstreamNodeID)
	if up != "" {
		return up
	}
	return ""
}

func (h *Handlers) publicDialogueProducerID(lookup *shareapi.Lookup) string {
	if lookup == nil {
		return ""
	}
	if publicShareKind(lookup) == shareapi.KindReview {
		return strings.TrimSpace(lookup.Link.NodeID)
	}
	if h.Eng != nil {
		if id, _ := h.Eng.GateReactInfo(lookup.Link.RunID, lookup.Link.NodeID); strings.TrimSpace(id) != "" {
			return strings.TrimSpace(id)
		}
	}
	return h.publicGateProducerID(lookup)
}

func (h *Handlers) publicLiveACP(runID, nodeID string) []models.AcpEvent {
	if h.Eng == nil || strings.TrimSpace(runID) == "" || strings.TrimSpace(nodeID) == "" {
		return nil
	}
	ev, ok, err := h.Eng.LiveNodeEvents(context.Background(), runID, nodeID)
	if err != nil || !ok || len(ev) == 0 {
		return nil
	}
	return ev
}

func (h *Handlers) publicConversation(runID, nodeID string) *models.ReactConversation {
	if h.Runs == nil || strings.TrimSpace(runID) == "" || strings.TrimSpace(nodeID) == "" {
		return nil
	}
	var conv models.ReactConversation
	if err := h.Runs.DB().Where("run_id = ? AND node_id = ?", runID, nodeID).
		Order("iteration desc, id desc").First(&conv).Error; err != nil {
		return nil
	}
	return &conv
}

func (h *Handlers) publicUpstreamArtifact(runID, primaryName string) (name, content string) {
	const upstreamName = "clarified_requirement.json"
	if h.Arts == nil || strings.TrimSpace(runID) == "" {
		return "", ""
	}
	if strings.EqualFold(strings.TrimSpace(primaryName), upstreamName) {
		return "", ""
	}
	a, ok := h.Arts.GetRecord(context.Background(), runID, upstreamName)
	if !ok || a.PrivateFile || strings.TrimSpace(a.Content) == "" {
		return "", ""
	}
	return upstreamName, a.Content
}

func (h *Handlers) publicGateArtifacts(lookup *shareapi.Lookup) (visualHTML, structName, structContent string) {
	if lookup == nil || h.Arts == nil || h.Eng == nil {
		return "", "", ""
	}
	// Only this human_gate's primary products (body_template / upstream produces
	// whitelist). Never scan the whole Run — other nodes' page.html / research.json
	// must not leak to an unauthenticated holder.
	items, err := h.Eng.ListGatePrimaryProducts(lookup.Link.RunID, lookup.Link.NodeID)
	if err != nil {
		return "", "", ""
	}
	for _, it := range items {
		a, ok := h.Arts.GetRecord(context.Background(), lookup.Link.RunID, it.Name)
		if !ok || a.PrivateFile {
			continue
		}
		kind := models.ArtifactKind(strings.ToLower(strings.TrimSpace(string(it.Kind))))
		name := strings.ToLower(it.Name)
		if kind == models.ArtifactKindHTML || name == "page.html" || strings.HasSuffix(name, ".html") {
			if visualHTML == "" {
				visualHTML = a.Content
			}
			continue
		}
		if structContent == "" && (kind == models.ArtifactKindJSON || strings.HasSuffix(name, ".json")) {
			structName = it.Name
			structContent = a.Content
		}
	}
	return visualHTML, structName, structContent
}

func (h *Handlers) checkPublicCSRF(c *gin.Context) bool {
	if strings.TrimSpace(c.GetHeader(headerShareRequest)) == "" {
		return false
	}
	host := h.trustedPublicHost(c)
	if host == "" {
		return false
	}
	origin := strings.TrimSpace(c.GetHeader("Origin"))
	if origin != "" {
		u, err := url.Parse(origin)
		if err != nil || u.Host == "" {
			return false
		}
		return strings.EqualFold(u.Host, host)
	}
	ref := strings.TrimSpace(c.GetHeader("Referer"))
	if ref != "" {
		u, err := url.Parse(ref)
		if err != nil || u.Host == "" {
			return false
		}
		return strings.EqualFold(u.Host, host)
	}
	// Embedded WebView may omit Origin/Referer; accept same-origin Fetch Metadata only.
	if strings.EqualFold(strings.TrimSpace(c.GetHeader("Sec-Fetch-Site")), "same-origin") {
		return true
	}
	return false
}

func applyPublicSecurityHeaders(c *gin.Context) {
	c.Header("Cache-Control", "no-store")
	c.Header("Pragma", "no-cache")
	c.Header("Referrer-Policy", "no-referrer")
	c.Header("X-Content-Type-Options", "nosniff")
	c.Header("X-Frame-Options", "DENY")
	c.Header("Content-Security-Policy", publicGateCSP)
	c.Writer.Header().Del("Access-Control-Allow-Origin")
	c.Writer.Header().Del("Access-Control-Allow-Methods")
	c.Writer.Header().Del("Access-Control-Allow-Headers")
}

const publicGateCSP = "default-src 'self'; script-src 'self' 'unsafe-inline'; style-src 'self' 'unsafe-inline'; img-src 'self' data:; media-src 'self' data: blob:; font-src 'self'; connect-src 'self'; frame-src 'self' blob:; frame-ancestors 'none'; base-uri 'self'; form-action 'self'"
