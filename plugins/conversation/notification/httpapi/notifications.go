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

// Config carries what the HTTP layer shares with the notification routes.
type Config struct {
	// Service returns the notification service, or nil when it is unavailable.
	Service func() notificationapi.Service
	// Username returns the signed-in account; ok is false without a session.
	Username func(*gin.Context) (string, bool)
	// WriteError and WriteErrorStatus write errors in the API error format.
	WriteError       func(*gin.Context, error)
	WriteErrorStatus func(*gin.Context, int, error)
	// AuthenticationRequired and InvalidBody are the shared API errors.
	AuthenticationRequired error
	InvalidBody            error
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

// start returns the service and the account, or writes the error.
func (h handlers) start(c *gin.Context) (notificationapi.Service, string, bool) {
	svc := h.Service()
	if svc == nil {
		h.WriteError(c, errUnavailable)
		return nil, "", false
	}
	username, ok := h.Username(c)
	username = strings.TrimSpace(username)
	if !ok || username == "" {
		h.WriteError(c, h.AuthenticationRequired)
		return nil, "", false
	}
	return svc, username, true
}

// list returns a paginated slice of chat inbox rows plus true totals.
func (h handlers) list(c *gin.Context) {
	svc, username, ok := h.start(c)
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
	result, err := svc.ListPage(username, filter, page, pageSize)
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
	svc, username, ok := h.start(c)
	if !ok {
		return
	}
	var body markReadBody
	if err := c.ShouldBindJSON(&body); err != nil {
		h.WriteError(c, h.InvalidBody)
		return
	}
	if err := svc.MarkRead(username, body.SessionID); err != nil {
		if errors.Is(err, notificationapi.ErrSessionIDRequired) {
			h.WriteErrorStatus(c, http.StatusBadRequest, err)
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
	svc, username, ok := h.start(c)
	if !ok {
		return
	}
	if err := svc.MarkAllRead(username); err != nil {
		h.fail(c, err)
		return
	}
	c.JSON(http.StatusOK, statusResponse{Status: statusOK})
}

func (h handlers) fail(c *gin.Context, err error) {
	if errors.Is(err, notificationapi.ErrUsernameRequired) {
		h.WriteError(c, h.AuthenticationRequired)
		return
	}
	h.WriteError(c, err)
}
