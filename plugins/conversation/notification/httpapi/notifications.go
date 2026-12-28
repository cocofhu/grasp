// Package httpapi serves the notification inbox of the signed-in account.
package httpapi

import (
	"errors"
	"net/http"
	"slices"
	"strconv"
	"strings"

	"github.com/gin-gonic/gin"

	apperr "github.com/cocofhu/grasp/kernel/errors"
	conversationcodes "github.com/cocofhu/grasp/plugins/conversation/api/errcodes"
	notificationapi "github.com/cocofhu/grasp/plugins/conversation/notification/api"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/sessionstate"
)

// statusOK acknowledges a successful marker write.
const statusOK = "ok"

const (
	statusCompleted = "completed"
	statusFailed    = "failed"
)

var errUnavailable = apperr.New(http.StatusServiceUnavailable, conversationcodes.NotificationsUnavailable, "notifications unavailable", nil)

// Config binds the selected notification service to the authenticated API.
type Config struct {
	Service notificationapi.Service
	// Username writes the authentication error when there is no signed-in account.
	Username   func(*gin.Context) (string, bool)
	WriteError func(*gin.Context, error)
}

// Register adds GET /notifications, POST /notifications/read and
// POST /notifications/read-all to api, in that order.
func Register(api gin.IRoutes, cfg Config) {
	h := handlers{cfg}
	api.GET("/notifications", h.list)
	api.POST("/notifications/read", h.markRead)
	api.POST("/notifications/read-all", h.markAllRead)
}

type handlers struct{ Config }

type markReadBody struct {
	SessionID string `json:"sessionId"`
}

type statusResponse struct {
	Status string `json:"status"`
}

// start checks availability before asking for the signed-in account.
func (h handlers) start(c *gin.Context) (string, bool) {
	if h.Service == nil {
		h.WriteError(c, errUnavailable)
		return "", false
	}
	return h.Username(c)
}

// list returns a paginated slice of chat inbox rows plus true totals.
func (h handlers) list(c *gin.Context) {
	username, ok := h.start(c)
	if !ok {
		return
	}
	page := 1
	pageSize := notificationapi.DefaultPageSize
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
	result, err := h.Service.ListPage(username, filter, page, pageSize)
	if err != nil {
		h.fail(c, err)
		return
	}
	// Keep the lifecycle state inside the service. Only the wire contract
	// calls a closed session completed, regardless of the task outcome.
	result.Items = slices.Clone(result.Items)
	for i := range result.Items {
		switch sessionstate.Status(result.Items[i].Status) {
		case sessionstate.Closed:
			result.Items[i].Status = statusCompleted
		case sessionstate.Error:
			result.Items[i].Status = statusFailed
		default:
			h.fail(c, errUnavailable)
			return
		}
	}
	if result.Items == nil {
		result.Items = []notificationapi.Item{}
	}
	c.JSON(http.StatusOK, result)
}

// markRead inserts a read row for one sessionId.
func (h handlers) markRead(c *gin.Context) {
	username, ok := h.start(c)
	if !ok {
		return
	}
	var body markReadBody
	if err := c.ShouldBindJSON(&body); err != nil {
		h.WriteError(c, apperr.New(http.StatusBadRequest, apperr.InvalidRequestBody, "invalid request body", nil))
		return
	}
	if err := h.Service.MarkRead(username, body.SessionID); err != nil {
		if errors.Is(err, notificationapi.ErrSessionIDRequired) {
			h.WriteError(c, apperr.Wrap(err, http.StatusBadRequest, conversationcodes.NotificationSessionRequired, notificationapi.ErrSessionIDRequired.Error(), nil))
			return
		}
		h.fail(c, err)
		return
	}
	c.JSON(http.StatusOK, statusResponse{Status: statusOK})
}

// markAllRead marks every unread terminal run as read for the user. The
// client sends no id list; the server scans the inbox itself.
func (h handlers) markAllRead(c *gin.Context) {
	username, ok := h.start(c)
	if !ok {
		return
	}
	if err := h.Service.MarkAllRead(username); err != nil {
		h.fail(c, err)
		return
	}
	c.JSON(http.StatusOK, statusResponse{Status: statusOK})
}

func (h handlers) fail(c *gin.Context, err error) {
	if errors.Is(err, notificationapi.ErrUsernameRequired) {
		h.WriteError(c, apperr.New(http.StatusUnauthorized, apperr.AuthenticationRequired, "unauthorized", nil))
		return
	}
	h.WriteError(c, err)
}
