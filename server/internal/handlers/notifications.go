package handlers

import (
	"errors"
	"net/http"
	"strconv"
	"strings"

	"github.com/cocofhu/grasp/internal/apperr"
	auth "github.com/cocofhu/grasp/internal/identity/compat/authhttp"
	"github.com/cocofhu/grasp/internal/services"

	"github.com/gin-gonic/gin"
)

var errNotificationsUnavailable = apperr.New(http.StatusServiceUnavailable, apperr.NotificationsUnavailable, "notifications unavailable", nil)

type markNotificationReadBody struct {
	RunID string `json:"runId"`
}

func (h *Handlers) notificationUsername(c *gin.Context) (string, bool) {
	sess, ok := auth.GetSession(c)
	if !ok || sess == nil {
		writeError(c, errAuthenticationRequired)
		return "", false
	}
	username := strings.TrimSpace(sess.Username)
	if username == "" {
		writeError(c, errAuthenticationRequired)
		return "", false
	}
	return username, true
}

// ListNotifications returns a paginated slice of terminal-run inbox rows plus true totals.
func (h *Handlers) ListNotifications(c *gin.Context) {
	if h.Notifications == nil {
		writeError(c, errNotificationsUnavailable)
		return
	}
	username, ok := h.notificationUsername(c)
	if !ok {
		return
	}

	page := 1
	pageSize := services.DefaultNotificationPageSize
	filter := strings.TrimSpace(strings.ToLower(c.Query("filter")))
	if filter == "" {
		filter = "all"
	}
	if v := strings.TrimSpace(c.Query("page")); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n > 0 {
			page = n
		}
	}
	if v := strings.TrimSpace(c.Query("pageSize")); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n > 0 {
			pageSize = n
		}
	}

	result, err := h.Notifications.ListPage(username, filter, page, pageSize)
	if err != nil {
		if errors.Is(err, services.ErrNotificationUsernameRequired) {
			writeError(c, errAuthenticationRequired)
			return
		}
		writeError(c, err)
		return
	}
	if result.Items == nil {
		result.Items = []services.NotificationItemDTO{}
	}
	c.JSON(http.StatusOK, result)
}

// MarkNotificationRead inserts a read row for one runId.
func (h *Handlers) MarkNotificationRead(c *gin.Context) {
	if h.Notifications == nil {
		writeError(c, errNotificationsUnavailable)
		return
	}
	username, ok := h.notificationUsername(c)
	if !ok {
		return
	}
	var body markNotificationReadBody
	if err := c.ShouldBindJSON(&body); err != nil {
		writeError(c, errInvalidRequestBody)
		return
	}
	if err := h.Notifications.MarkRead(username, body.RunID); err != nil {
		if errors.Is(err, services.ErrNotificationRunIDRequired) {
			writeErrorStatus(c, http.StatusBadRequest, err)
			return
		}
		if errors.Is(err, services.ErrNotificationUsernameRequired) {
			writeError(c, errAuthenticationRequired)
			return
		}
		writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"status": apiStatusOK})
}

// MarkAllNotificationsRead marks every unread terminal run as read for the user.
// The client must not send an id list; the server scans the inbox itself.
func (h *Handlers) MarkAllNotificationsRead(c *gin.Context) {
	if h.Notifications == nil {
		writeError(c, errNotificationsUnavailable)
		return
	}
	username, ok := h.notificationUsername(c)
	if !ok {
		return
	}
	if err := h.Notifications.MarkAllRead(username); err != nil {
		if errors.Is(err, services.ErrNotificationUsernameRequired) {
			writeError(c, errAuthenticationRequired)
			return
		}
		writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"status": apiStatusOK})
}
