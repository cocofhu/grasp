package handlers

import (
	"net/http"
	"net/url"
	"strconv"

	"github.com/gin-gonic/gin"

	apperr "github.com/cocofhu/grasp/kernel/errors"
	previewapi "github.com/cocofhu/grasp/plugins/preview/api"
)

func projectAbsent(c *gin.Context) {
	writeError(c, apperr.New(http.StatusNotFound, apperr.ResourceNotFound, "project resource unavailable", nil))
}

func (h *Handlers) ownedProject(c *gin.Context) (string, bool) {
	user, ok := h.sessionUser(c)
	if !ok {
		return "", false
	}
	rows, err := h.Projects.List(c.Request.Context(), user)
	if err != nil {
		writeError(c, err)
		return "", false
	}
	for _, p := range rows {
		if p.ID == c.Param("projectId") {
			return user, true
		}
	}
	projectAbsent(c)
	return "", false
}

func (h *Handlers) projectPreviews(c *gin.Context) {
	user, ok := h.ownedProject(c)
	if !ok {
		return
	}
	shots, ok := h.Preview.(previewapi.Shots)
	if !ok || h.Conversation == nil {
		projectAbsent(c)
		return
	}
	ctx := c.Request.Context()
	id := c.Param("projectId")
	enabled, err := shots.AutoShots(ctx, id)
	if err != nil {
		writeError(c, err)
		return
	}
	sessions, err := h.Conversation.List(ctx, user, "")
	if err != nil {
		writeError(c, err)
		return
	}
	space := c.Query("spaceId")
	cursor, _ := strconv.Atoi(c.Query("cursor"))
	cursor = max(0, cursor)
	total := 0
	items := []gin.H{}
	for _, session := range sessions {
		if session.ProjectID != id || space != "" && session.SpaceID != space {
			continue
		}
		p, err := h.Preview.ActivePreview(session.ID)
		if err != nil {
			writeError(c, err)
			return
		}
		if p == nil {
			continue
		}
		total++
		if total <= cursor || len(items) >= 24 {
			continue
		}
		row := gin.H{"sessionId": session.ID, "spaceId": session.SpaceID, "title": session.Title, "registration": p.RegistrationID, "label": p.Label, "port": p.Port}
		if p.URL != "" {
			if addr, err := url.Parse(p.URL); err == nil {
				row["domain"] = addr.Hostname()
			}
		} else if enabled {
			row["thumbnail"] = shots.Thumbnail(ctx, p.RegistrationID)
			_, running := h.Preview.ConversationPreviewSession(session.ID, user)
			row["running"] = running
		}
		items = append(items, row)
	}
	c.Header("Cache-Control", "private, no-store")
	c.JSON(http.StatusOK, gin.H{"items": items, "total": total, "auto": enabled})
}

func (h *Handlers) previewPolicy(c *gin.Context) {
	if _, ok := h.ownedProject(c); !ok {
		return
	}
	shots, ok := h.Preview.(previewapi.Shots)
	var in struct {
		Enabled *bool `json:"enabled"`
	}
	if !ok || c.ShouldBindJSON(&in) != nil || in.Enabled == nil {
		projectAbsent(c)
		return
	}
	if err := shots.SetAutoShots(c.Request.Context(), c.Param("projectId"), *in.Enabled); err != nil {
		writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"ok": true})
}

func (h *Handlers) GetThumbnail(c *gin.Context) {
	if !h.previewSession(c) {
		return
	}
	shots, ok := h.Preview.(previewapi.Shots)
	if !ok {
		projectAbsent(c)
		return
	}
	reg, _ := strconv.ParseUint(c.Query("registration"), 10, 64)
	width, _ := strconv.Atoi(c.Query("w"))
	data, err := shots.ReadShot(c.Request.Context(), c.Param("id"), uint(reg), c.Query("v"), width)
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
	reg, _ := strconv.ParseUint(c.Query("registration"), 10, 64)
	if !ok || shots.ChangeShot(c.Request.Context(), c.Param("id"), uint(reg), refresh) != nil {
		projectAbsent(c)
		return
	}
	c.JSON(http.StatusOK, gin.H{"ok": true})
}

func (h *Handlers) RefreshThumbnail(c *gin.Context) { h.changeThumbnail(c, true) }
func (h *Handlers) ClearThumbnail(c *gin.Context)   { h.changeThumbnail(c, false) }
