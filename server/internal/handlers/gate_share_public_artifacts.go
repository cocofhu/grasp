package handlers

import (
	"net/http"
	"strings"

	"github.com/cocofhu/grasp/internal/apperr"
	"github.com/cocofhu/grasp/internal/artifact/api"
	"github.com/cocofhu/grasp/internal/engine"
	"github.com/cocofhu/grasp/internal/handlers/internal/runview"
	"github.com/cocofhu/grasp/internal/mcp"
	"github.com/cocofhu/grasp/internal/models"
	shareapi "github.com/cocofhu/grasp/internal/share/api"
	gateshare "github.com/cocofhu/grasp/internal/share/presentation"
	"github.com/gin-gonic/gin"
)

// PublicGateArtifacts lists Run-level artifact metadata for ShareLinkKindReview
// holders. Content is loaded on demand via PublicGateArtifactContent.
func (h *Handlers) PublicGateArtifacts(c *gin.Context) {
	applyPublicSecurityHeaders(c)
	if !h.publicRateLimit(c, gateshare.RateBucketPreview) {
		return
	}
	lookup, st, ok := h.publicReviewShareLookup(c)
	if !ok {
		return
	}
	if st != shareapi.StateActive {
		c.JSON(http.StatusOK, gin.H{"status": st})
		return
	}
	arts := make([]gin.H, 0)
	if h.Arts != nil {
		for _, a := range h.Arts.ByRun(c.Request.Context(), lookup.Link.RunID) {
			if a.PrivateFile || mcp.IsFeedbackArtifactName(a.Name) {
				continue
			}
			arts = append(arts, publicArtifactMetaDTO(a))
		}
	}
	out := gin.H{"status": st, "artifacts": arts}
	if lookup.Run.Graph.Nodes != nil {
		out["nodes"] = runview.GraphNodes(lookup.Run.Graph, true)
	}
	// The stage draws a read-only workflow for this conversation's node.
	// Status is the latest execution only — never outputs, events, or tokens.
	if id := strings.TrimSpace(lookup.Link.NodeID); id != "" {
		out["nodeId"] = id
	}
	if h.Runs != nil {
		out["nodeRuns"] = publicNodeStatusDTO(h.Runs.States(lookup.Link.RunID))
	}
	c.JSON(http.StatusOK, out)
}

// publicNodeStatusDTO keeps the latest execution status per node. States are
// ordered oldest→newest, so the last row for a node wins. Nodes with no row
// are omitted; the client must not invent "pending" for a missing map.
func publicNodeStatusDTO(states []models.StateRun) gin.H {
	out := gin.H{}
	for _, s := range states {
		id := strings.TrimSpace(s.NodeID)
		status := models.NodeRunStatus(strings.TrimSpace(string(s.Status)))
		if id == "" || !status.Valid() {
			continue
		}
		row := gin.H{"nodeId": id, "status": status}
		if s.Iteration > 0 {
			row["iteration"] = s.Iteration
		}
		out[id] = row
	}
	return out
}

// PublicGateArtifactContent returns one artifact's full content for a valid
// ShareLinkKindReview token (name path segment, not internal id).
func (h *Handlers) PublicGateArtifactContent(c *gin.Context) {
	applyPublicSecurityHeaders(c)
	if !h.publicRateLimit(c, gateshare.RateBucketPreview) {
		return
	}
	lookup, st, ok := h.publicReviewShareLookup(c)
	if !ok {
		return
	}
	name := strings.TrimSpace(c.Param("name"))
	if name == "" {
		writeLegacyError(c, apperr.New(http.StatusBadRequest, apperr.ArtifactNameInvalid, "The artifact name is invalid", nil), "invalid_name", nil)
		return
	}
	if st != shareapi.StateActive {
		c.JSON(http.StatusOK, gin.H{"status": st})
		return
	}
	if h.Arts == nil {
		writeLegacyError(c, errArtifactRecordNotFound, "not_found", nil)
		return
	}
	// The feedback ledger stays internal; answer as if it did not exist.
	a, ok := h.Arts.GetRecord(c.Request.Context(), lookup.Link.RunID, name)
	if !ok || a.PrivateFile || mcp.IsFeedbackArtifactName(a.Name) {
		writeLegacyError(c, errArtifactRecordNotFound, "not_found", nil)
		return
	}
	content := a.Content
	etag := engine.ArtifactETag(content, a.SizeBytes, a.UpdatedAt)
	rev := a.Revision
	if rev < 1 {
		rev = 1
	}
	out := gin.H{
		"id": a.ID, "name": a.Name, "kind": a.Kind, "nodeId": a.NodeID,
		"sizeBytes": a.SizeBytes, "createdAt": a.CreatedAt, "content": content,
		"etag": etag, "revision": rev,
	}
	if !a.UpdatedAt.IsZero() {
		out["updatedAt"] = a.UpdatedAt
	}
	c.Header("ETag", etag)
	c.JSON(http.StatusOK, out)
}

// publicReviewShareLookup validates a review share or drawer bearer token for
// artifact routes. human_gate and other kinds are rejected without leaking
// artifact scope. Drawer tokens are read-only here (decide / ticket keep
// ValidTokenShape).
func (h *Handlers) publicReviewShareLookup(c *gin.Context) (*shareapi.Lookup, shareapi.LinkState, bool) {
	if h.ShareApprovals == nil || h.Eng == nil {
		writeLegacyError(c, apperr.New(http.StatusServiceUnavailable, apperr.ShareUnavailable, "The sharing service is unavailable", nil), "unavailable", nil)
		return nil, shareapi.StateUnset, false
	}
	token := strings.TrimSpace(c.GetHeader(headerShareToken))
	if token == "" || !gateshare.ValidCredentialShape(token) {
		c.JSON(http.StatusOK, gin.H{"status": "invalid"})
		return nil, shareapi.StateUnset, false
	}
	lookup, st, err := h.ShareApprovals.LookupByToken(c.Request.Context(), token)
	if err != nil || lookup == nil || st == shareapi.StateNone {
		c.JSON(http.StatusOK, gin.H{"status": "invalid"})
		return nil, shareapi.StateUnset, false
	}
	if publicShareKind(lookup) != shareapi.KindReview {
		writeLegacyError(c, apperr.New(http.StatusForbidden, apperr.ReviewShareRequired, "This action requires a review link", nil), "not_review_share", nil)
		return nil, shareapi.StateUnset, false
	}
	return lookup, st, true
}

// publicArtifactMetaDTO shapes artifact metadata for public review share lists.
// Content and run-scoped identifiers are omitted (aligned with preview DTO).
func publicArtifactMetaDTO(a api.Artifact) gin.H {
	rev := a.Revision
	if rev < 1 {
		rev = 1
	}
	out := gin.H{
		"id": a.ID, "name": a.Name, "kind": a.Kind, "nodeId": a.NodeID,
		"sizeBytes": a.SizeBytes, "createdAt": a.CreatedAt, "revision": rev,
	}
	if !a.UpdatedAt.IsZero() {
		out["updatedAt"] = a.UpdatedAt
	}
	return out
}
