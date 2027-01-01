package handlers

import (
	"context"
	"errors"
	"net/http"
	"strconv"

	"github.com/gin-gonic/gin"

	apperr "github.com/cocofhu/grasp/kernel/errors"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/message"
	previewapi "github.com/cocofhu/grasp/plugins/preview/api"
)

func projectAbsent(c *gin.Context) {
	writeError(c, apperr.New(http.StatusNotFound, apperr.ResourceNotFound, "project resource unavailable", nil))
}

// Only an active grant may select another account's catalog. Restrict it to
// explicitly shared chats before the database counts or paginates any rows.
func (h *Handlers) previewProject(c *gin.Context, policy bool) (context.Context, string, bool) {
	ctx := c.Request.Context()
	actor, ok := h.sessionUser(c)
	if !ok {
		return ctx, "", false
	}
	owner, ok := h.sandboxExecutionOwner(ctx, actor, c.Param("projectId"))
	if !ok || policy && actor != owner {
		projectAbsent(c)
		return ctx, "", false
	}
	if owner != actor {
		ctx = message.ProjectChatsOnly(ctx)
	}
	return ctx, owner, true
}

func (h *Handlers) projectPreviews(c *gin.Context) {
	ctx, owner, ok := h.previewProject(c, false)
	if !ok {
		return
	}
	shots, ok := h.Preview.(previewapi.Shots)
	if !ok || h.Conversation == nil {
		projectAbsent(c)
		return
	}
	id := c.Param("projectId")
	enabled, err := shots.AutoShots(ctx, id)
	if err != nil {
		writeError(c, err)
		return
	}
	cursor, _ := strconv.Atoi(c.Query("cursor"))
	items, total, err := shots.ProjectPreviews(ctx, owner, id, c.Query("spaceId"), max(0, cursor), enabled)
	if err != nil {
		writeError(c, err)
		return
	}
	c.Header("Cache-Control", "private, no-store")
	c.JSON(http.StatusOK, gin.H{"items": items, "total": total, "auto": enabled})
}

func (h *Handlers) previewPolicy(c *gin.Context) {
	if _, _, ok := h.previewProject(c, true); !ok {
		return
	}
	shots, ok := h.Preview.(previewapi.Shots)
	var in struct {
		Enabled *bool `json:"enabled"`
	}
	if !ok {
		projectAbsent(c)
		return
	}
	if c.ShouldBindJSON(&in) != nil || in.Enabled == nil {
		writeError(c, apperr.New(http.StatusBadRequest, apperr.RequestInvalid, "invalid preview policy", nil))
		return
	}
	if err := shots.SetAutoShots(c.Request.Context(), c.Param("projectId"), *in.Enabled); err != nil {
		writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"ok": true})
}

func previewRegistration(c *gin.Context) (uint, bool) {
	id, err := strconv.ParseUint(c.Query("registration"), 10, strconv.IntSize)
	if err != nil || id == 0 {
		return 0, false
	}
	return uint(id), true
}

// DeleteSessionPreview does not accept a sandbox, port or process ID from
// the client. Shared chats use the same execution grant as the preview itself.
func (h *Handlers) DeleteSessionPreview(c *gin.Context) {
	session, ok := h.OwnedSession(c, c.Param("id"))
	if !ok {
		return
	}
	id, valid := previewRegistration(c)
	remover, ok := h.Preview.(previewapi.Remover)
	if !valid || !ok {
		projectAbsent(c)
		return
	}
	ctx := c.Request.Context()
	const stopRequested = "true"
	stop := c.Query("stop") == stopRequested
	// Managed services have their own stop operation, revision and run ID.
	// A preview of one of their ports must never bypass that control.
	if services, ok := h.Sbx.(projectServiceProvider); ok && stop && session.ProjectID != "" {
		rec := h.activePreview(ctx, session.ID)
		if rec == nil || rec.RegistrationID != id {
			projectAbsent(c)
			return
		}
		rows, err := services.ProjectServices(ctx, session.ProjectID)
		if err != nil {
			writeError(c, err)
			return
		}
		for _, row := range rows {
			if row.RunID != "" && row.Port == rec.Port && rec.Port > 0 {
				stop = false
				break
			}
		}
	}
	result, err := remover.RemovePreview(ctx, session.ID, id, stop)
	switch {
	case errors.Is(err, previewapi.ErrRegistrationGone):
		projectAbsent(c)
	case errors.Is(err, previewapi.ErrStopFailed):
		writeError(c, apperr.Wrap(err, http.StatusConflict, apperr.RequestConflict, "preview shutdown unconfirmed", nil))
	case err != nil:
		writeError(c, err)
	default:
		c.JSON(http.StatusOK, gin.H{"result": result})
	}
}

func (h *Handlers) GetThumbnail(c *gin.Context) {
	if !h.previewSession(c) {
		return
	}
	shots, ok := h.Preview.(previewapi.Shots)
	reg, valid := previewRegistration(c)
	if !ok || !valid {
		projectAbsent(c)
		return
	}
	width, _ := strconv.Atoi(c.Query("w"))
	data, err := shots.ReadShot(c.Request.Context(), c.Param("id"), reg, c.Query("v"), width)
	if err != nil {
		projectAbsent(c)
		return
	}
	c.Header("Cache-Control", "private, no-store")
	c.Header("X-Content-Type-Options", "nosniff")
	c.Data(http.StatusOK, "image/webp", data)
}

func (h *Handlers) changeThumbnail(c *gin.Context, refresh bool) {
	if !h.previewSession(c) {
		return
	}
	shots, ok := h.Preview.(previewapi.Shots)
	reg, valid := previewRegistration(c)
	if !ok || !valid || shots.ChangeShot(c.Request.Context(), c.Param("id"), reg, refresh) != nil {
		projectAbsent(c)
		return
	}
	c.JSON(http.StatusOK, gin.H{"ok": true})
}

func (h *Handlers) RefreshThumbnail(c *gin.Context) { h.changeThumbnail(c, true) }
func (h *Handlers) ClearThumbnail(c *gin.Context)   { h.changeThumbnail(c, false) }
