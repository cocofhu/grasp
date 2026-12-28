package httpapi

import (
	"errors"
	"net/http"
	"strconv"

	"github.com/gin-gonic/gin"

	apperr "github.com/cocofhu/grasp/kernel/errors"
	artifactcodes "github.com/cocofhu/grasp/plugins/artifact/api/errcodes"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/attachments"
)

func (h Config) shareError(c *gin.Context, err error) {
	if errors.Is(err, attachments.ErrNotFound) {
		h.WriteError(c, errArtifactRecordNotFound)
		return
	}
	h.lookupFailed(c, err)
}

func (h Config) sessionVersion(c *gin.Context) (attachments.FileRef, bool) {
	if _, ok := h.Session(c, c.Param("id")); !ok {
		return attachments.FileRef{}, false
	}
	rev, err := strconv.Atoi(c.Param("rev"))
	if err != nil || rev < 1 {
		h.WriteError(c, apperr.New(http.StatusBadRequest, artifactcodes.ArtifactRevisionInvalid, "invalid revision", nil))
		return attachments.FileRef{}, false
	}
	return attachments.FileRef{ID: c.Param("artifactId"), Revision: rev}, true
}

// Only the owning conversation may enumerate history. Incoming cards already
// carry their exact readable revisions and cannot discover any siblings.
func (h Config) sessionVersions(c *gin.Context) {
	id := c.Param("id")
	if _, ok := h.Session(c, id); !ok {
		return
	}
	file := c.Param("artifactId")
	owner, ok, err := h.Artifacts.ArtifactSession(c.Request.Context(), file)
	if err != nil {
		h.lookupFailed(c, err)
		return
	}
	if !ok || owner != id {
		h.WriteError(c, errArtifactRecordNotFound)
		return
	}
	c.Header("Cache-Control", "no-store")
	h.versions(c, file)
}

func (h Config) sessionDownload(c *gin.Context) {
	ref, ok := h.sessionVersion(c)
	if !ok {
		return
	}
	file, err := h.Artifacts.OpenSessionFile(c.Request.Context(), c.Param("id"), ref)
	if err != nil {
		h.shareError(c, err)
		return
	}
	serveOpenFile(c, file, true)
}

func (h Config) shares(c *gin.Context) {
	ref, ok := h.sessionVersion(c)
	if !ok {
		return
	}
	user, ok := h.User(c)
	if !ok {
		return
	}
	id := c.Param("id")
	ctx := c.Request.Context()
	if c.Request.Method == http.MethodGet {
		targets, err := h.Artifacts.ShareTargets(ctx, user, id, ref)
		if err != nil {
			h.shareError(c, err)
			return
		}
		c.Header("Cache-Control", "no-store")
		c.JSON(http.StatusOK, targets)
		return
	}
	if err := h.Artifacts.SetShare(ctx, user, id, c.Param("target"), ref, c.Request.Method == http.MethodDelete); err != nil {
		h.shareError(c, err)
		return
	}
	c.Status(http.StatusNoContent)
}
