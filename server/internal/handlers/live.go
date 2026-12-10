package handlers

import (
	"encoding/json"
	"net/http"
	"strings"

	previewapi "github.com/cocofhu/grasp/internal/preview/api"

	"github.com/cocofhu/grasp/internal/apperr"
	shareapi "github.com/cocofhu/grasp/internal/share/api"
	gateshare "github.com/cocofhu/grasp/internal/share/presentation"
	"github.com/gin-gonic/gin"
)

// LiveSessions lists a node's Live variant sessions (newest first) and
// whether Live is on for it.
func (h *Handlers) LiveSessions(c *gin.Context) {
	runID, nodeID := c.Param("id"), c.Param("nodeId")
	c.JSON(http.StatusOK, liveSessionsBody(h, runID, nodeID))
}

func liveSessionsBody(h *Handlers, runID, nodeID string) gin.H {
	sessions := h.Eng.LiveSessions(runID, nodeID, false)
	if sessions == nil {
		sessions = []previewapi.Session{}
	}
	return gin.H{"enabled": h.Eng.LiveEnabled(runID, nodeID), "sessions": sessions}
}

// publicLiveSession strips run ids and owners from a session for share-link
// and drawer viewers (same fields as the public live frame).
func publicLiveSession(s *previewapi.Session) map[string]any {
	if s == nil {
		return nil
	}
	b, err := json.Marshal(s)
	if err != nil {
		return nil
	}
	var m map[string]any
	if json.Unmarshal(b, &m) != nil {
		return nil
	}
	return gateshare.PublicLiveSession(m)
}

func publicLiveSessionsBody(h *Handlers, runID, nodeID string) gin.H {
	list := h.Eng.LiveSessions(runID, nodeID, false)
	out := make([]map[string]any, 0, len(list))
	for i := range list {
		if m := publicLiveSession(&list[i]); m != nil {
			out = append(out, m)
		}
	}
	return gin.H{"status": shareapi.StateActive, "enabled": h.Eng.LiveEnabled(runID, nodeID), "sessions": out}
}

// publicLiveLookup resolves an active review share/embed credential with
// reply permission, writing the error response itself when it fails.
func (h *Handlers) publicLiveLookup(c *gin.Context, token string) (*shareapi.Lookup, bool) {
	if h.ShareApprovals == nil || h.Eng == nil {
		writeLegacyError(c, apperr.New(http.StatusServiceUnavailable, apperr.LiveUnavailable, "Live variants are unavailable", nil), "unavailable", nil)
		return nil, false
	}
	token = strings.TrimSpace(token)
	if token == "" || !gateshare.ValidCredentialShape(token) {
		c.JSON(http.StatusOK, gin.H{"status": "invalid"})
		return nil, false
	}
	lookup, st, err := h.ShareApprovals.LookupByToken(c.Request.Context(), token)
	if err != nil || lookup == nil || st != shareapi.StateActive {
		c.JSON(http.StatusOK, gin.H{"status": publicShareStatus(st)})
		return nil, false
	}
	if publicShareKind(lookup) != shareapi.KindReview {
		c.JSON(http.StatusOK, gin.H{"status": shareapi.StateActive, "enabled": false, "sessions": []previewapi.Session{}})
		return nil, false
	}
	return lookup, true
}

// PublicLiveSessions is LiveSessions for a share link or drawer credential.
func (h *Handlers) PublicLiveSessions(c *gin.Context) {
	applyPublicSecurityHeaders(c)
	if !h.publicRateLimit(c, gateshare.RateBucketPreview) {
		return
	}
	lookup, ok := h.publicLiveLookup(c, c.GetHeader(headerShareToken))
	if !ok {
		return
	}
	c.JSON(http.StatusOK, publicLiveSessionsBody(h, lookup.Link.RunID, lookup.Link.NodeID))
}

// PublicLiveDiscardAll is LiveDiscardAll for a share link or drawer credential.
func (h *Handlers) PublicLiveDiscardAll(c *gin.Context) {
	applyPublicSecurityHeaders(c)
	if !h.publicRateLimit(c, gateshare.RateBucketPreview) {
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
	lookup, ok := h.publicLiveLookup(c, body.Token)
	if !ok {
		return
	}
	if !gateshare.Allow(lookup.Link.PermissionPreset, gateshare.ActionLive) {
		writePublicError(c, errPublicLiveDenied, nil)
		return
	}
	lane, ok := h.requestLane(c, body.Token, lookup)
	if !ok {
		return
	}
	n, err := h.Eng.DiscardAllLiveAs(h.publicTurnOwner(c.Request.Context(), body.Token, lane), lookup.Link.RunID, lookup.Link.NodeID)
	if err != nil {
		h.writePublicReactErr(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"status": apiStatusOK, "discarding": n})
}
