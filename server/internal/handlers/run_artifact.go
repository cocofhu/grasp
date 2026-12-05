package handlers

import (
	"net/http"
	"strings"

	"github.com/cocofhu/grasp/internal/apperr"
	"github.com/cocofhu/grasp/internal/engine"

	"github.com/gin-gonic/gin"
)

type runArtifactSaveBody struct {
	Content *string `json:"content"`
}

// SaveRunArtifact stores a human edit of one run artifact (waiting_human with
// an idle session, or failed). Optional If-Match enables conflict detection.
func (h *Handlers) SaveRunArtifact(c *gin.Context) {
	var b runArtifactSaveBody
	if err := c.ShouldBindJSON(&b); err != nil || b.Content == nil {
		writeError(c, apperr.New(http.StatusBadRequest, apperr.InvalidRequestBody, "the request body must be {content}", nil))
		return
	}
	actor := h.auditActorFromContext(c)
	username := ""
	if !actor.Unattributable {
		username = actor.Username
	}
	ifMatch := strings.TrimSpace(c.GetHeader("If-Match"))
	res, err := h.Eng.SaveRunArtifact(c.Param("id"), c.Param("name"), *b.Content, ifMatch, username)
	if err != nil {
		ae, ok := engine.AsArtifactEditError(err)
		if !ok {
			writeError(c, err)
			return
		}
		extra := gin.H{}
		if ae.Revision > 0 {
			extra["revision"] = ae.Revision
		}
		if ae.Field != "" {
			extra["field"] = ae.Field
		}
		writeCodedError(c, ae.Err, extra)
		return
	}
	c.Header("ETag", res.ETag)
	c.JSON(http.StatusOK, gin.H{
		"id": res.ID, "name": res.Name, "kind": res.Kind, "sizeBytes": res.SizeBytes,
		"updatedAt": res.UpdatedAt, "etag": res.ETag, "nodeId": res.NodeID,
		"content": res.Content, "revision": res.Revision, "changed": res.Changed,
	})
}
