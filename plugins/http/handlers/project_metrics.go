package handlers

import (
	"context"
	"net/http"
	"strconv"
	"time"

	"github.com/gin-gonic/gin"

	apperr "github.com/cocofhu/grasp/kernel/errors"
	"github.com/cocofhu/grasp/plugins/projects/workspaces/api/membership"
	sandboxapi "github.com/cocofhu/grasp/plugins/sandbox/records/api"
)

func (h *Handlers) projectMetrics(c *gin.Context) {
	user, ok := h.sessionUser(c)
	if !ok {
		return
	}
	roster, ok := h.Projects.(interface {
		Members(context.Context, string, string) (membership.Roster, error)
	})
	ctx := c.Request.Context()
	id := c.Param("projectId")
	if !ok {
		projectAbsent(c)
		return
	}
	if _, err := roster.Members(ctx, user, id); err != nil {
		projectAbsent(c)
		return
	}
	provider, ok := h.Sbx.(interface {
		Metrics(context.Context, string, int64, int64) (sandboxapi.MetricsWindow, error)
	})
	if !ok {
		projectAbsent(c)
		return
	}
	now := time.Now().UnixMilli()
	from, to := now-900000, now
	if c.Query("from") != "" || c.Query("to") != "" {
		from, _ = strconv.ParseInt(c.Query("from"), 10, 64)
		to, _ = strconv.ParseInt(c.Query("to"), 10, 64)
	}
	if from < now-30*86400000-60000 || to > now+60000 || from >= to || to-from > 30*86400000 {
		writeError(c, apperr.New(http.StatusBadRequest, apperr.RequestInvalid, "invalid metrics range", nil))
		return
	}
	out, err := provider.Metrics(ctx, id, from, to)
	if err != nil {
		writeError(c, apperr.New(http.StatusServiceUnavailable, apperr.APIServiceUnavailable, "sandbox metrics unavailable", nil))
		return
	}
	c.Header("Cache-Control", "private, no-store")
	c.JSON(http.StatusOK, out)
}
