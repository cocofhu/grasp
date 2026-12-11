package handlers

import (
	"bytes"
	"encoding/json"
	"net/http"
	"strings"
	"time"

	"github.com/cocofhu/grasp/internal/apperr"
	"github.com/cocofhu/grasp/internal/models"
	"github.com/cocofhu/grasp/internal/pagebridge"
	gateshare "github.com/cocofhu/grasp/internal/share/presentation"

	"github.com/cocofhu/grasp/internal/share"
	shareapi "github.com/cocofhu/grasp/internal/share/api"
	"github.com/gin-gonic/gin"
	"github.com/gorilla/websocket"
	"github.com/rs/zerolog/log"
)

const (
	publicEventsAuthTimeout = 5 * time.Second
	// publicEventsReadLimit bounds client frames; page_result carries a
	// truncated page state.
	publicEventsReadLimit = 256 << 10
)

type publicEventsAuth struct {
	Token   string `json:"token"`
	Visitor string `json:"visitor"`
}

// PublicGateEvents streams leak-free review/ACP frames for the share-link
// workbench. Token is sent as the first JSON message (never in the URL).
func (h *Handlers) PublicGateEvents(c *gin.Context) {
	applyPublicSecurityHeaders(c)
	if isDrawer(c) && !sameOriginRequest(c) {
		writePublicError(c, errPublicCSRF, nil)
		return
	}
	if !h.publicRateLimit(c, gateshare.RateBucketPreview) {
		return
	}
	if !h.approvalTransportAvailable(c) || h.Eng == nil {
		writeLegacyError(c, apperr.New(http.StatusServiceUnavailable, apperr.ShareUnavailable, "The sharing service is unavailable", nil), "unavailable", nil)
		return
	}
	conn, err := upgrader.Upgrade(c.Writer, c.Request, nil)
	if err != nil {
		log.Debug().Err(err).Msg("public gate events websocket upgrade failed")
		return
	}
	defer func() { _ = conn.Close() }()

	_ = conn.SetReadDeadline(time.Now().Add(publicEventsAuthTimeout))
	_, data, err := conn.ReadMessage()
	if err != nil {
		return
	}
	var auth publicEventsAuth
	if json.Unmarshal(data, &auth) != nil {
		_ = conn.WriteJSON(gin.H{"type": "error", "status": "invalid"})
		return
	}
	token := strings.TrimSpace(auth.Token)
	if token == "" || !gateshare.ValidCredentialShape(token) {
		_ = conn.WriteJSON(gin.H{"type": "error", "status": "invalid"})
		return
	}
	lookup, st, err := h.approvalLookup(c, token)
	if err != nil || lookup == nil || st != shareapi.StateActive {
		_ = conn.WriteJSON(gin.H{"type": "error", "status": publicShareStatus(st)})
		return
	}
	producerID := h.publicDialogueProducerID(lookup)
	if producerID == "" {
		producerID = strings.TrimSpace(lookup.Link.NodeID)
	}
	if producerID == "" {
		_ = conn.WriteJSON(gin.H{"type": "error", "status": "invalid"})
		return
	}
	lane, ok := h.publicLane(c.Request.Context(), token, lookup, auth.Visitor)
	if !ok {
		_ = conn.WriteJSON(gin.H{"type": "error", "status": "visitor_required"})
		return
	}
	configureEventHeartbeat(conn, eventPongWait)
	// Subscribe before advertising ready so events published right after the
	// client sees ready are not lost to a subscribe race.
	runID := lookup.Link.RunID
	ch, unsub := h.Eng.Broker().Subscribe(runID)
	defer unsub()
	if err := conn.WriteJSON(gin.H{"type": "ready"}); err != nil {
		return
	}
	h.seedPublicDialogue(conn, lookup, producerID, lane)
	w := &wsWriter{conn: conn}
	imageBase := func() int { return h.publicDialogueImageBase(lookup, producerID, lane) }

	// Only drawer tokens may offer their page to the agent; a share-link
	// workbench is not a preview page.
	var pc *pagebridge.Conn
	if h.PageBridge != nil && share.IsEmbedSessionToken(token) && lookup.Node != nil && models.PreviewCapableNode(lookup.Node.Caps) {
		pc = h.PageBridge.Attach(pagebridge.Key{RunID: runID, NodeID: producerID, Owner: h.publicTurnOwner(c.Request.Context(), token, lane)}, w.write)
		defer pc.Detach()
	}
	conn.SetReadLimit(publicEventsReadLimit)

	ping := h.tickers.NewTicker(eventPingPeriod)
	defer ping.Stop()

	readDone := make(chan struct{})
	go func() {
		defer close(readDone)
		for {
			_, data, err := conn.ReadMessage()
			if err != nil {
				_ = conn.Close()
				return
			}
			_ = conn.SetReadDeadline(time.Now().Add(eventPongWait))
			handlePublicPageFrame(pc, data)
		}
	}()

	for {
		select {
		case <-ping.Done():
			return
		case <-readDone:
			return
		case msg, open := <-ch:
			if !open {
				return
			}
			if isDialogueFrameFor(msg, producerID, lane) {
				if out, ok := h.publicDialogueFrame(runID, producerID, lane, lookup.Link.ID); ok {
					if err := w.write(out); err != nil {
						return
					}
				}
				continue
			}
			out, ok := gateshare.FilterPublicLaneFrame(msg, producerID, lane, imageBase)
			if !ok {
				continue
			}
			if err := w.write(out); err != nil {
				return
			}
		case <-ping.C:
			if err := writeEventHeartbeat(conn, w.write); err != nil {
				return
			}
		}
	}
}

func (h *Handlers) seedPublicDialogue(conn *websocket.Conn, lookup *shareapi.Lookup, producerID, lane string) {
	if h.Eng == nil || lookup == nil || conn == nil {
		return
	}
	runID := lookup.Link.RunID
	base := h.publicDialogueImageBase(lookup, producerID, lane)
	imageBase := func() int { return base }
	if out, ok := h.publicDialogueFrame(runID, producerID, lane, lookup.Link.ID); ok {
		_ = conn.WriteMessage(websocket.TextMessage, out)
	}
	if lane != "" {
		h.seedVisitorDialogue(conn, runID, producerID, lane, imageBase)
		return
	}
	busy := false
	if snap, ok := h.Eng.ReviewSessionSnapshotFor(runID, producerID); ok {
		busy = snap.Busy || snap.Waiting > 0
		payload := map[string]any{
			"type":    "review",
			"runId":   runID,
			"nodeId":  producerID,
			"event":   "queue_state",
			"waiting": snap.Waiting,
			"items":   snap.Items,
			"busy":    snap.Busy,
		}
		if snap.ActiveItem != nil {
			payload["activeItem"] = snap.ActiveItem
		}
		raw, err := json.Marshal(payload)
		if err == nil {
			if out, ok := gateshare.FilterPublicBrokerFrame(raw, producerID, imageBase); ok {
				_ = conn.WriteMessage(websocket.TextMessage, out)
			}
		}
	} else if h.Eng.HasLiveReviewSession(runID, producerID) {
		waiting, thinking := h.Eng.ReviewSessionState(runID, producerID)
		busy = thinking || waiting > 0
	}
	// Idle sessions still hold the last turn's snapshot; seeding it would
	// paint the previous reply into the next turn's bubble.
	if !busy {
		return
	}
	if ev := h.publicLiveACP(runID, producerID); len(ev) > 0 {
		raw, err := json.Marshal(map[string]any{
			"type":   "acp",
			"runId":  runID,
			"nodeId": producerID,
			"events": ev,
			"busy":   true,
		})
		if err == nil {
			if out, ok := gateshare.FilterPublicBrokerFrame(raw, producerID, imageBase); ok {
				_ = conn.WriteMessage(websocket.TextMessage, out)
			}
		}
	}
}

// seedVisitorDialogue replays a visitor lane's queue and in-flight stream.
func (h *Handlers) seedVisitorDialogue(conn *websocket.Conn, runID, producerID, lane string, imageBase func() int) {
	snap, ok := h.Eng.VisitorSessionSnapshot(runID, producerID, lane)
	if !ok {
		return
	}
	payload := map[string]any{
		"type": "review", "runId": runID, "nodeId": producerID, "event": "queue_state",
		"waiting": snap.Waiting, "items": snap.Items, "busy": snap.Busy,
	}
	if snap.ActiveItem != nil {
		payload["activeItem"] = snap.ActiveItem
	}
	writeSeedFrame(conn, payload, producerID, imageBase)
	if !snap.Busy && snap.Waiting == 0 {
		return
	}
	if ev := h.Eng.VisitorLiveEvents(runID, producerID, lane); len(ev) > 0 {
		writeSeedFrame(conn, map[string]any{
			"type": "acp", "runId": runID, "nodeId": producerID, "events": ev, "busy": true,
		}, producerID, imageBase)
	}
}

func writeSeedFrame(conn *websocket.Conn, payload map[string]any, producerID string, imageBase func() int) {
	raw, err := json.Marshal(payload)
	if err != nil {
		return
	}
	if out, ok := gateshare.FilterPublicBrokerFrame(raw, producerID, imageBase); ok {
		_ = conn.WriteMessage(websocket.TextMessage, out)
	}
}

// publicDialogueImageBase returns how many opaque image indexes the persisted
// dialogue turns already occupy, so WS queue/active frames continue the series.
func (h *Handlers) publicDialogueImageBase(lookup *shareapi.Lookup, producerID, lane string) int {
	return len(gateshare.DialogueImageCatalog(h.publicLaneTurns(lookup, producerID, lane), nil, nil))
}

// isDialogueFrameFor peeks at a broker frame without decoding its rows: the
// dialogue of producerID on this viewer's lane.
func isDialogueFrameFor(raw []byte, producerID, lane string) bool {
	if !bytes.Contains(raw, []byte(`"type":"dialogue"`)) {
		return false
	}
	var head struct {
		Type   models.PublicRunFrameKind `json:"type"`
		NodeID string                    `json:"nodeId"`
		Lane   string                    `json:"lane"`
	}
	return json.Unmarshal(raw, &head) == nil && head.Type == models.PublicRunFrameKindDialogue && head.NodeID == producerID && head.Lane == lane
}

// publicDialogueFrame is the node's current dialogue, redacted, as one full
// frame. Tail frames are never forwarded: a viewer's image indexes and
// fields come from the whole state.
func (h *Handlers) publicDialogueFrame(runID, producerID, lane, linkID string) ([]byte, bool) {
	if h.Eng == nil {
		return nil, false
	}
	st, ok := h.Eng.PublicLaneDialogueSnapshot(runID, producerID, lane, linkID)
	if !ok {
		return nil, false
	}
	b, err := json.Marshal(st)
	return b, err == nil
}

// publicDialogueValue is the preview DTO's dialogue on the viewer's lane.
func (h *Handlers) publicDialogueValue(runID, producerID, lane, linkID string) any {
	if h.Eng == nil || producerID == "" {
		return nil
	}
	if st, ok := h.Eng.PublicLaneDialogueSnapshot(runID, producerID, lane, linkID); ok {
		return st
	}
	return nil
}
