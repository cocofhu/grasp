package handlers

import (
	"errors"
	"net/http"
	"strconv"

	"github.com/cocofhu/grasp/internal/apperr"
	"github.com/cocofhu/grasp/internal/engine"
	"github.com/cocofhu/grasp/internal/models"
	"github.com/cocofhu/grasp/internal/services"
	"github.com/gin-gonic/gin"
)

// ListArtifacts pages artifacts across the workspace;
// workflowId narrows to one workflow, session=1 to workflow-less artifacts.
func (h *Handlers) ListArtifacts(c *gin.Context) {
	f := services.ArtifactFilter{
		WorkflowID: c.Query("workflowId"),
		Session:    c.Query("session") == "1",
		Q:          c.Query("q"),
	}
	if f.Session && f.WorkflowID != "" {
		writeError(c, apperr.New(http.StatusBadRequest, apperr.ArtifactFilterConflict, "workflowId and session are mutually exclusive", nil))
		return
	}
	pg, ok := parsePagination(c)
	if !ok {
		return
	}
	if c.Query("groupBy") == string(artifactGroupingRun) {
		arts, total := h.Arts.AllPageByRun(f, pg.Page, pg.PageSize)
		c.JSON(http.StatusOK, paginatedResponse(arts, int(total), pg.Page, pg.PageSize))
		return
	}
	arts, total := h.Arts.AllPage(f, pg.Page, pg.PageSize)
	c.JSON(http.StatusOK, paginatedResponse(arts, int(total), pg.Page, pg.PageSize))
}

// ArtifactTree returns per-workflow artifact counts for the
// Artifacts page sidebar.
func (h *Handlers) ArtifactTree(c *gin.Context) {
	tree, err := h.Arts.Tree()
	if err != nil {
		writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, tree)
}

// ArtifactContent returns a single artifact's full record including its
// content (the list/run DTOs omit content to stay lightweight).
func (h *Handlers) ArtifactContent(c *gin.Context) {
	a, ok := h.Arts.GetByID(c.Param("id"))
	if !ok {
		writeError(c, errArtifactRecordNotFound)
		return
	}

	content := a.Content
	if a.Kind == models.ArtifactKindVideo || a.Kind == models.ArtifactKindAudio || a.Kind == models.ArtifactKindPDF || a.Kind == models.ArtifactKindFile {
		content = ""
	}
	etag := engine.ArtifactETag(content, a.SizeBytes, a.UpdatedAt)
	out := gin.H{
		"id": a.ID, "runId": a.RunID, "nodeId": a.NodeID, "workflowId": a.WorkflowID, "workflowName": a.WorkflowName,
		"name": a.Name, "kind": a.Kind, "sizeBytes": a.SizeBytes,
		"mimeType": a.MimeType, "sha256": a.SHA256,
		"createdAt": a.CreatedAt, "content": content, "etag": etag,
	}
	rev := a.Revision
	if rev < 1 {
		rev = 1
	}
	out["revision"] = rev
	if !a.UpdatedAt.IsZero() {
		out["updatedAt"] = a.UpdatedAt
	}
	c.Header("ETag", etag)
	c.JSON(http.StatusOK, out)
}

// ArtifactVersions lists archived snapshots for one artifact (metadata only).
func (h *Handlers) ArtifactVersions(c *gin.Context) {
	a, ok := h.Arts.GetByID(c.Param("id"))
	if !ok {
		writeError(c, errArtifactRecordNotFound)
		return
	}
	c.JSON(http.StatusOK, h.Arts.ListVersions(a.ID))
}

// ArtifactVersionContent returns one archived snapshot including its content.
func (h *Handlers) ArtifactVersionContent(c *gin.Context) {
	a, ok := h.Arts.GetByID(c.Param("id"))
	if !ok {
		writeError(c, errArtifactRecordNotFound)
		return
	}
	rev, err := strconv.Atoi(c.Param("rev"))
	if err != nil || rev < 1 {
		writeError(c, apperr.New(http.StatusBadRequest, apperr.ArtifactRevisionInvalid, "invalid revision", nil))
		return
	}
	ver, ok := h.Arts.GetVersion(a.ID, rev)
	if !ok {
		writeError(c, apperr.New(http.StatusNotFound, apperr.ArtifactVersionNotFound, "artifact version not found", nil))
		return
	}
	if ver.Kind == models.ArtifactKindVideo || ver.Kind == models.ArtifactKindAudio || ver.Kind == models.ArtifactKindPDF || ver.Kind == models.ArtifactKindFile {
		ver.Content = ""
	}
	c.JSON(http.StatusOK, gin.H{
		"artifactId": ver.ArtifactID,
		"revision":   ver.Revision,
		"nodeId":     ver.NodeID,
		"kind":       ver.Kind,
		"mimeType":   ver.MimeType,
		"sha256":     ver.SHA256,
		"sizeBytes":  ver.SizeBytes,
		"createdAt":  ver.CreatedAt,
		"content":    ver.Content,
	})
}

func (h *Handlers) DownloadArtifact(c *gin.Context) {
	h.serveArtifactFile(c, true)
}

// DeleteArtifact hard-deletes one artifact by id. Success is 204 No Content
// (no body). Missing id → 404; owning run not terminal → 409.
func (h *Handlers) DeleteArtifact(c *gin.Context) {
	if err := h.Arts.DeleteByID(c.Param("id")); err != nil {
		switch {
		case errors.Is(err, services.ErrArtifactNotFound):
			writeError(c, errArtifactRecordNotFound)
		case errors.Is(err, services.ErrArtifactRunNotTerminal):
			writeErrorStatus(c, http.StatusConflict, err)
		default:
			writeError(c, err)
		}
		return
	}
	c.Status(http.StatusNoContent)
}
